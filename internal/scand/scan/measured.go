// SPDX-License-Identifier: GPL-3.0-or-later

package scan

import (
	"context"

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
}

var _ actions.WorkflowMeasured = &workflowMeasured{}

// DialNDT implements [actions.WorkflowMeasured].
func (m *workflowMeasured) DialNDT(ctx context.Context) (actions.WorkflowNDTConn, error) {
	uconn, err := unixrpc.DialUnix(ctx, m.env, m.ndtSocket)
	if err != nil {
		return nil, err
	}
	return ndtrpc.NewClientConn(uconn), nil
}

// Ptnop implements [actions.WorkflowMeasured].
func (m *workflowMeasured) Ptnop() actions.WorkflowPtnopConn {
	return m.ptnop
}
