// SPDX-License-Identifier: GPL-3.0-or-later

package controlrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
)

// maxResponseBodySize is the maximum response body size that [*Client] reads.
const maxResponseBodySize = 1 << 20

// callTimeout is the timeout of a single disable, enable, or trigger request.
// The server answers after a few file system operations, so we only need
// to catch a server that does not answer.
const callTimeout = 10 * time.Second

// Client calls the control RPCs of `sonda-scand`.
//
// Use [NewClient] to construct.
type Client struct {
	hc *http.Client
}

// NewClient creates and returns a new [*Client] that connects to the
// control socket at socketPath (e.g., `/run/sonda/scand/control.sock`).
func NewClient(env *testable.Environ, socketPath string) *Client {
	// We do not clone [http.DefaultTransport] because it reads the proxy
	// from the environment, which makes no sense for a Unix socket.
	txp := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return env.Dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return &Client{&http.Client{Transport: txp}}
}

// Cancel cancels a pending or running job.
func (c *Client) Cancel(ctx context.Context, jobID jobcontrol.JobID) error {
	return c.call(ctx, pathCancel, cancelRequest{JobID: jobID})
}

// Disable disables a workflow.
func (c *Client) Disable(ctx context.Context, workflow string) error {
	return c.call(ctx, pathDisable, workflowRequest{Workflow: workflow})
}

// Enable enables a workflow.
func (c *Client) Enable(ctx context.Context, workflow string) error {
	return c.call(ctx, pathEnable, workflowRequest{Workflow: workflow})
}

// Jobs returns the pending and running jobs, sorted by workflow, and
// then the last terminated jobs, the last terminated first.
func (c *Client) Jobs(ctx context.Context) ([]jobcontrol.Info, error) {
	// 1. Send the request. The host is ignored: we always dial the socket.
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req := runtimex.PanicOnError1(http.NewRequestWithContext(
		ctx, http.MethodGet, "http://localhost"+pathJobs, nil))
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// 2. Read the response, choosing the error as in roundTrip.
	var jresp jobsResponse
	err = json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodySize)).Decode(&jresp)
	switch {
	case jresp.Error != "":
		return nil, errors.New(jresp.Error)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("controlrpc: unexpected status: %s", resp.Status)
	case err != nil:
		return nil, err
	}
	infos := make([]jobcontrol.Info, 0, len(jresp.Jobs))
	for _, entry := range jresp.Jobs {
		infos = append(infos, jobcontrol.Info{
			ID:        entry.JobID,
			State:     entry.JobState,
			Workflow:  entry.Workflow,
			StartTime: entry.StartTime,
			EndTime:   entry.EndTime,
			Result:    entry.JobResult,
		})
	}
	return infos, nil
}

// Trigger asks to run a workflow as soon as possible, and
// returns the ID and the state of its job.
func (c *Client) Trigger(ctx context.Context, workflow string) (JobInfo, error) {
	resp, err := c.roundTrip(ctx, pathTrigger, workflowRequest{Workflow: workflow})
	if err != nil {
		return JobInfo{}, err
	}
	return JobInfo{JobID: resp.JobID, State: resp.JobState}, nil
}

// Workflows returns the workflows, sorted by name.
func (c *Client) Workflows(ctx context.Context) ([]WorkflowInfo, error) {
	// 1. Send the request. The host is ignored: we always dial the socket.
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req := runtimex.PanicOnError1(http.NewRequestWithContext(
		ctx, http.MethodGet, "http://localhost"+pathWorkflows, nil))
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// 2. Read the response, choosing the error as in roundTrip.
	var wresp workflowsResponse
	err = json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodySize)).Decode(&wresp)
	switch {
	case wresp.Error != "":
		return nil, errors.New(wresp.Error)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("controlrpc: unexpected status: %s", resp.Status)
	case err != nil:
		return nil, err
	}
	return wresp.Workflows, nil
}

func (c *Client) call(ctx context.Context, path string, apiReq any) error {
	_, err := c.roundTrip(ctx, path, apiReq)
	return err
}

func (c *Client) roundTrip(ctx context.Context, path string, apiReq any) (simpleResponse, error) {
	// 1. Send the request. The host is ignored: we always dial the socket.
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	body := runtimex.PanicOnError1(json.Marshal(apiReq))
	req := runtimex.PanicOnError1(http.NewRequestWithContext(
		ctx, http.MethodPost, "http://localhost"+path, bytes.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return simpleResponse{}, err
	}
	defer resp.Body.Close()

	// 2. Read the response. The error message of the server is the most
	// specific error. Otherwise, the status is more specific than a decoding
	// error (e.g., the mux answers 404 with a plain text body).
	var sresp simpleResponse
	err = json.NewDecoder(io.LimitReader(resp.Body, maxResponseBodySize)).Decode(&sresp)
	switch {
	case sresp.Error != "":
		return sresp, errors.New(sresp.Error)
	case resp.StatusCode != http.StatusOK:
		return sresp, fmt.Errorf("controlrpc: unexpected status: %s", resp.Status)
	default:
		return sresp, err
	}
}
