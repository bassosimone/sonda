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
)

// journalRequestTimeout is the timeout of a single journal request. The
// server answers within [journalCalmDelay] plus [journalPollTimeout], and
// we add a margin for the transfer.
const journalRequestTimeout = journalCalmDelay + journalPollTimeout + 5*time.Second

// journalFollowInterval is the time between two requests when following
// and there is no run to read (no run yet, or the run is over).
const journalFollowInterval = time.Second

// errNotYetStarted indicates that the server answered 202 Accepted because
// the run selected with since has not started yet.
var errNotYetStarted = errors.New("controlrpc: run not yet started")

// JournalOptions contains the options for [*Client.Journal].
type JournalOptions struct {
	// Follow keeps reading after the end of the run, switching to newer runs.
	Follow bool

	// HasSince selects the run using Since.
	HasSince bool

	// Logger reports lost bytes and run switches.
	Logger *slog.Logger

	// Since selects the oldest run with sequence number >= Since (e.g., the
	// value returned by [*Client.Trigger]). Used only when HasSince is true.
	Since uint64

	// Workflow is the workflow name (e.g., `ndt.yml`), or the empty
	// string to read the logs of the process serving the control socket.
	Workflow string
}

// Journal reads the journal and writes its lines to w.
//
// Each Write contains one or more whole lines, each ending with a newline.
// Thus, w may filter the lines without reassembling them.
//
// It reads the newest run of the workflow. Without Follow, it returns nil
// when the run is over or when it has read all the lines that exist. With
// Follow, it waits for the run to start, and after the end of the run, it
// switches to the next run. Then, it returns only on error, including
// when ctx is done.
//
// With HasSince, it reads the run selected by Since, waiting for it to start,
// and returns nil at the end of the run, ignoring Follow.
//
// Lines may be lost when the journal overwrites them before we read them,
// in which case we log a warning. When following, we also miss a run when
// two runs start between two consecutive checks for a new run.
func (c *Client) Journal(ctx context.Context, w io.Writer, opts *JournalOptions) error {
	var (
		hasSeq bool
		seq    uint64
		offset uint64
		lines  journalLines
		follow = opts.Follow && !opts.HasSince
		wait   = opts.Follow || opts.HasSince
	)
	for {
		// 1. Read the next chunk of the run, or of the newest run. With
		// since, we use it only until we know the seq of the run.
		meta, data, err := c.journalOnce(ctx, &journalRequest{
			workflow: opts.Workflow,
			hasSeq:   hasSeq,
			seq:      seq,
			hasSince: opts.HasSince && !hasSeq,
			since:    opts.Since,
			offset:   offset,
			wait:     wait,
		})
		switch {
		case errors.Is(err, errNotYetStarted):
			if err := journalSleep(ctx); err != nil {
				return err
			}
			continue
		case errors.Is(err, ErrNotFound) && follow:
			if hasSeq {
				// The journal evicted the run while we were reading it.
				opts.Logger.Warn("journal: run evicted", slog.Uint64("seq", seq))
				hasSeq, offset, lines = false, 0, journalLines{}
			}
			if err := journalSleep(ctx); err != nil {
				return err
			}
			continue
		case err != nil:
			return err
		}
		if !hasSeq {
			hasSeq, seq = true, meta.Seq
		}

		// 2. Write the complete lines, handling lost bytes. When offset is
		// zero, the run started before the oldest byte in the buffer, so
		// we skip the cut line without warning: we never had those bytes.
		if meta.Start > offset {
			if offset > 0 {
				opts.Logger.Warn("journal: lost bytes", slog.Uint64("count", meta.Start-offset))
			}
			lines.lose()
		}
		offset = meta.Start + uint64(len(data))
		if out := lines.add(data); len(out) > 0 {
			if _, err := w.Write(out); err != nil {
				return err
			}
		}

		// 3. Decide whether to continue reading the run.
		switch {
		case !meta.EOF && len(data) > 0:
			continue // there may be more data
		case !meta.EOF && wait:
			continue // the long poll timed out
		case !meta.EOF:
			return nil // we read all the lines that exist
		}
		if lines.incomplete() {
			opts.Logger.Warn("journal: dropping incomplete last line")
		}
		if !follow {
			return nil
		}

		// 4. Wait for a newer run, then read it from the start.
		newSeq, err := c.journalWaitNewRun(ctx, opts.Workflow, seq)
		if err != nil {
			return err
		}
		opts.Logger.Info("journal: new run", slog.Uint64("seq", newSeq))
		seq, offset, lines = newSeq, 0, journalLines{}
	}
}

// journalWaitNewRun polls the newest run of the workflow until its
// seq differs from seq, and returns the new seq.
func (c *Client) journalWaitNewRun(ctx context.Context, workflow string, seq uint64) (uint64, error) {
	for {
		if err := journalSleep(ctx); err != nil {
			return 0, err
		}
		meta, _, err := c.journalOnce(ctx, &journalRequest{workflow: workflow, wait: false})
		switch {
		case errors.Is(err, ErrNotFound):
			continue // the journal evicted all the runs of the workflow
		case err != nil:
			return 0, err
		case meta.Seq != seq:
			return meta.Seq, nil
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
// [ErrNotFound]. A 202 status returns [errNotYetStarted].
func (c *Client) journalOnce(ctx context.Context, jr *journalRequest) (*journalMetadata, []byte, error) {
	// 1. Send the request. The host is ignored: we always dial the socket.
	query := url.Values{}
	query.Set("workflow", jr.workflow)
	if jr.hasSeq {
		query.Set("seq", strconv.FormatUint(jr.seq, 10))
	}
	if jr.hasSince {
		query.Set("since", strconv.FormatUint(jr.since, 10))
	}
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
	case resp.StatusCode == http.StatusAccepted:
		return nil, nil, errNotYetStarted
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

// add adds data and returns the complete lines, if any. The returned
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
	out := slices.Clone(la.pending[:index+1])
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
