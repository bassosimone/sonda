// SPDX-License-Identifier: GPL-3.0-or-later

// Package journal records the events that the workflows emit.
package journal

import (
	"io"
	"sync"
)

// historySize is the number of past [*Buffer] we remember.
const historySize = 16

// bufferSize is the size of each [*Buffer] (256 KiB).
const bufferSize = 1 << 18

// State contains the journal state.
//
// Construct using [New].
type State struct {
	mu  sync.Mutex
	p   uint64
	rec [historySize]*Buffer
}

// New returns a new [*State].
func New() *State {
	return &State{
		mu:  sync.Mutex{},
		p:   0,
		rec: [historySize]*Buffer{},
	}
}

// OnWorkflowRunStart returns an [io.WriteCloser] that records every event
// emitted by the workflow with the given name and stops recording when the
// [io.WriteCloser] is closed.
func (sx *State) OnWorkflowRunStart(name string) io.WriteCloser {
	sx.mu.Lock()
	defer sx.mu.Unlock()
	buf := &Buffer{
		data: [bufferSize]byte{},
		eof:  false,
		mu:   sync.Mutex{},
		name: name,
		off:  0,
		seq:  sx.p,
	}
	sx.rec[sx.p%historySize] = buf
	sx.p++
	return buf
}

// Buffer buffers the events of a specific workflow run.
type Buffer struct {
	data [bufferSize]byte
	eof  bool
	mu   sync.Mutex
	name string
	off  uint64
	seq  uint64
}

var _ io.WriteCloser = &Buffer{}

// Close marks the [*Buffer] as closed and stops buffering event bytes.
func (b *Buffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.eof = true
	return nil
}

// Write possibly buffers the given data into the [*Buffer] unless it has been closed.
func (b *Buffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.eof {
		return len(data), nil
	}
	b.updateLocked(data)
	return len(data), nil
}

func (b *Buffer) updateLocked(data []byte) {
	for len(data) > 0 {
		n := copy(b.data[b.off%bufferSize:bufferSize], data)
		b.off += uint64(n)
		data = data[n:]
	}
}
