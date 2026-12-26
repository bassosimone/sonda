// SPDX-License-Identifier: GPL-3.0-or-later

package scan

import (
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/bassosimone/sonda/internal/scand/actions"
)

// workflowMeasured implements [actions.WorkflowMeasured].
type workflowMeasured struct {
	ptnop *ptnoprpc.ClientConn
}

var _ actions.WorkflowMeasured = &workflowMeasured{}

// Ptnop implements [actions.WorkflowMeasured].
func (m *workflowMeasured) Ptnop() actions.WorkflowPtnopConn {
	return m.ptnop
}
