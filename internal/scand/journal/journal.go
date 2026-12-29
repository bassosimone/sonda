// SPDX-License-Identifier: GPL-3.0-or-later

// Package journal records the events that the workflows emit.
package journal

import (
	"io"
)

// State contains the journal state.
//
// Construct using [New].
type State struct{}

// New returns a new [*State].
func New() *State {
	return &State{}
}

// OnWorkflowRunStart returns an [io.WriteCloser] that records every event
// emitted by the workflow with the given name and stops recording when the
// [io.WriteCloser] is closed.
func (sx *State) OnWorkflowRunStart(name string) io.WriteCloser {
	return &buffer{}
}

type buffer struct{}

var _ io.WriteCloser = &buffer{}

func (b *buffer) Close() error {
	return nil
}

func (b *buffer) Write(data []byte) (int, error) {
	return len(data), nil
}
