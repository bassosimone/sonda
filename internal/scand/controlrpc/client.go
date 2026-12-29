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

// Disable disables a workflow.
func (c *Client) Disable(ctx context.Context, workflow string) error {
	return c.call(ctx, pathDisable, workflow, &simpleResponse{})
}

// Enable enables a workflow.
func (c *Client) Enable(ctx context.Context, workflow string) error {
	return c.call(ctx, pathEnable, workflow, &simpleResponse{})
}

// Trigger asks to run a workflow as soon as possible. On success, it returns
// the value to use as [JournalOptions.Since] to follow the triggered run.
func (c *Client) Trigger(ctx context.Context, workflow string) (uint64, error) {
	var resp triggerResponse
	err := c.call(ctx, pathTrigger, workflow, &resp)
	return resp.Since, err
}

// response is a response containing an error message.
type response interface {
	errorMessage() string
}

func (r *simpleResponse) errorMessage() string { return r.Error }

func (r *triggerResponse) errorMessage() string { return r.Error }

// call sends the request and decodes the response into resp.
func (c *Client) call(ctx context.Context, path, workflow string, resp response) error {
	// 1. Send the request. The host is ignored: we always dial the socket.
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	body := runtimex.PanicOnError1(json.Marshal(workflowRequest{Workflow: workflow}))
	req := runtimex.PanicOnError1(http.NewRequestWithContext(
		ctx, http.MethodPost, "http://localhost"+path, bytes.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	httpResp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer httpResp.Body.Close()

	// 2. Read the response. The error message of the server is the most
	// specific error. Otherwise, the status is more specific than a decoding
	// error (e.g., the mux answers 404 with a plain text body).
	err = json.NewDecoder(io.LimitReader(httpResp.Body, maxResponseBodySize)).Decode(resp)
	switch {
	case resp.errorMessage() != "":
		return errors.New(resp.errorMessage())
	case httpResp.StatusCode != http.StatusOK:
		return fmt.Errorf("controlrpc: unexpected status: %s", httpResp.Status)
	default:
		return err
	}
}
