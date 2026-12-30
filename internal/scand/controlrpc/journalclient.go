// SPDX-License-Identifier: GPL-3.0-or-later

package controlrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
)

// journalRequestTimeout is the timeout of a single journal request. The
// server answers within [journalCalmDelay] plus [journalPollTimeout], and
// we add a margin for the transfer.
const journalRequestTimeout = journalCalmDelay + journalPollTimeout + 5*time.Second

// journalFollowInterval is the time between two requests when following
// a workflow that did not run yet.
const journalFollowInterval = time.Second

// JournalOptions contains the options for [*Client.Journal].
type JournalOptions struct {
	// Follow keeps waiting for new lines.
	Follow bool

	// JobID is the job to read, or the empty string to use Workflow. It
	// is an error to set both.
	JobID jobcontrol.JobID

	// Logger reports lost bytes.
	Logger *slog.Logger

	// Workflow is the workflow name (e.g., `ndt.yml`), or the empty
	// string to read the logs of the process serving the control socket.
	Workflow string
}

// Journal reads the journal and writes its lines to w.
//
// Each Write contains one or more whole lines, each ending with a newline.
// Thus, w may filter the lines without reassembling them.
//
// It reads the events of the job, or of all the runs of the workflow. Without
// Follow, it returns nil when it has read all the lines that exist. With Follow,
// it waits for new lines, and returns nil when the job has no more events, or
// an error, including when ctx is done.
//
// Lines may be lost when the journal overwrites them before we read them,
// in which case we log a warning.
func (c *Client) Journal(ctx context.Context, w io.Writer, opts *JournalOptions) error {
	req := &journalRequest{jobID: opts.JobID, workflow: opts.Workflow, offset: 0, wait: opts.Follow}
	lines := journalLines{}
	for {
		// 1. Request the bytes at the offset. When following, a missing workflow
		// did not run yet, possibly because the server restarted.
		meta, data, err := c.journalOnce(ctx, req)
		if errors.Is(err, ErrNotFound) && opts.Follow && opts.JobID == "" {
			req.offset, lines = 0, journalLines{}
			if err := journalSleep(ctx); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}

		// 2. Handle lost bytes. When the offset is zero, we skip the cut
		// line without warning: we never had those bytes.
		if meta.Start > req.offset {
			if req.offset > 0 {
				opts.Logger.Warn("journal: lost bytes", slog.Uint64("count", meta.Start-req.offset))
			}
			lines.lose()
		}

		// 3. Write the complete lines and advance.
		if out := lines.add(data); len(out) > 0 {
			if _, err := w.Write(out); err != nil {
				return err
			}
		}
		req.offset = meta.Start + uint64(len(data))

		// 4. Stop at the end, or when we do not want to wait for more data.
		if meta.EOF && lines.incomplete() {
			opts.Logger.Warn("journal: dropping incomplete last line")
		}
		if meta.EOF || (len(data) <= 0 && !opts.Follow) {
			return nil
		}
	}
}

// journalSleep sleeps for [journalFollowInterval], or until ctx is done.
func journalSleep(ctx context.Context) error {
	timer := time.NewTimer(journalFollowInterval)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// journalOnce sends a single journal request and returns the metadata and
// the data. A 404 status (e.g., no such run) returns an error wrapping
// [ErrNotFound].
func (c *Client) journalOnce(ctx context.Context, jr *journalRequest) (*journalMetadata, []byte, error) {
	// 1. Send the request. The host is ignored: we always dial the socket.
	query := url.Values{}
	query.Set("jobId", string(jr.jobID))
	query.Set("workflow", jr.workflow)
	query.Set("offset", strconv.FormatUint(jr.offset, 10))
	query.Set("wait", strconv.FormatBool(jr.wait))
	ctx, cancel := context.WithTimeout(ctx, journalRequestTimeout)
	defer cancel()
	req := runtimex.PanicOnError1(http.NewRequestWithContext(
		ctx, http.MethodGet, "http://localhost"+pathJournal+"?"+query.Encode(), nil))
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	// 2. Read the body. The limit is larger than a journal buffer (256 KiB)
	// plus the metadata line.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodySize))
	if err != nil {
		return nil, nil, err
	}

	// 3. Parse the metadata line. As in [*Client.call], the error message of
	// the server is the most specific error, then the status.
	var meta journalMetadata
	head, data, _ := bytes.Cut(body, []byte("\n"))
	err = json.Unmarshal(head, &meta)
	switch {
	case meta.Error != "" && resp.StatusCode == http.StatusNotFound:
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, meta.Error)
	case meta.Error != "":
		return nil, nil, errors.New(meta.Error)
	case resp.StatusCode != http.StatusOK:
		return nil, nil, fmt.Errorf("controlrpc: unexpected status: %s", resp.Status)
	case err != nil:
		return nil, nil, err
	}
	return &meta, data, nil
}

// journalLines reassembles the journal lines across chunks.
//
// The zero value is ready to use.
type journalLines struct {
	// pending contains the bytes after the last newline.
	pending []byte

	// skipping is true when we lost bytes and we must skip the
	// bytes until the next newline, which belong to a cut line.
	skipping bool
}

// add adds data and returns the complete nonempty lines, if any. The returned
// slice does not alias data or the internal state.
func (la *journalLines) add(data []byte) []byte {
	if la.skipping {
		index := bytes.IndexByte(data, '\n')
		if index < 0 {
			return nil
		}
		data = data[index+1:]
		la.skipping = false
	}
	la.pending = append(la.pending, data...)
	index := bytes.LastIndexByte(la.pending, '\n')
	if index < 0 {
		return nil
	}
	var out []byte
	for line := range bytes.Lines(la.pending[:index+1]) {
		if len(line) > 1 { // each run starts with an empty line
			out = append(out, line...)
		}
	}
	la.pending = slices.Clone(la.pending[index+1:])
	return out
}

// lose drops the incomplete line and skips the bytes until the next newline.
//
// When the lost bytes end exactly at the end of a line, we also skip the
// next line, which is complete: we cannot tell the two cases apart.
func (la *journalLines) lose() {
	la.pending = nil
	la.skipping = true
}

// incomplete returns whether there are bytes after the last newline.
func (la *journalLines) incomplete() bool {
	return len(la.pending) > 0
}
