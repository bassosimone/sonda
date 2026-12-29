// SPDX-License-Identifier: GPL-3.0-or-later

package scan

import (
	"context"
	"io"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/common/unixrpc"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/actions"
)

// workflowMeasured implements [actions.WorkflowMeasured].
type workflowMeasured struct {
	env       *testable.Environ
	ndtSocket string
	ptnop     *ptnoprpc.ClientConn

	// tee receives a copy of the events
	tee io.Writer
}

type teeWriterNeverFails struct {
	w io.Writer
}

var _ io.Writer = teeWriterNeverFails{}

func (t teeWriterNeverFails) Write(data []byte) (int, error) {
	_, _ = t.w.Write(data) // never fail because a failure here prevents writing the spool
	return len(data), nil
}

var _ actions.WorkflowMeasured = &workflowMeasured{}

func (m *workflowMeasured) DialNDT(ctx context.Context) (actions.WorkflowNDTConn, error) {
	uconn, err := unixrpc.DialUnix(ctx, m.env, m.ndtSocket)
	if err != nil {
		return nil, err
	}
	return &workflowNDTConnWithTee{ndtrpc.NewClientConn(uconn), m.tee}, nil
}

type workflowNDTConnWithTee struct {
	conn actions.WorkflowNDTConn
	tee  io.Writer
}

var _ actions.WorkflowNDTConn = &workflowNDTConnWithTee{}

func (c *workflowNDTConnWithTee) Call(ctx context.Context,
	req *ndtrpc.Request, events io.Writer) (*ndtrpc.Response, error) {
	return c.conn.Call(ctx, req, io.MultiWriter(events, c.tee))
}

func (c *workflowNDTConnWithTee) Close() error {
	return c.conn.Close()
}

func (m *workflowMeasured) Ptnop() actions.WorkflowPtnopConn {
	return &workflowPtnopConnWithTee{m.ptnop, m.tee}
}

type workflowPtnopConnWithTee struct {
	conn actions.WorkflowPtnopConn
	tee  io.Writer
}

var _ actions.WorkflowPtnopConn = &workflowPtnopConnWithTee{}

func (c *workflowPtnopConnWithTee) Call(ctx context.Context, req *ptnoprpc.Request,
	body io.Writer, events io.Writer) (*ptnoprpc.Response, error) {
	return c.conn.Call(ctx, req, body, io.MultiWriter(events, c.tee))
}
