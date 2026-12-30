// SPDX-License-Identifier: GPL-3.0-or-later

// Package journal records the events that the workflows emit, and the
// logs of `sonda-scand`.
package journal

import (
	"context"
	"errors"
	"io"
	"sync"
)

// historySize is the number of past [*Buffer] we remember.
const historySize = 16

// bufferSize is the size of each [*Buffer] (256 KiB).
const bufferSize = 1 << 18

// ScandName is the name of the [*Buffer] containing the logs of `sonda-scand`.
//
// Workflow names are the base names of `*.yml` files (see the
// `scheduler` package), so they never collide with it.
const ScandName = ""

// State contains the journal state.
//
// Construct using [New].
type State struct {
	mu        sync.Mutex
	p         uint64
	rec       [historySize]*Buffer
	scand     *Buffer
	workflows map[string]*Buffer
}

// New returns a new [*State].
func New() *State {
	return &State{
		mu:        sync.Mutex{},
		p:         0,
		rec:       [historySize]*Buffer{},
		scand:     newBuffer(ScandName, 0),
		workflows: map[string]*Buffer{},
	}
}

// ScandWriter returns the [io.Writer] recording the logs of `sonda-scand`.
//
// The journal never evicts or closes the returned [io.Writer], so its EOF is
// always false, and [*State.Lookup] and [*State.Get] with [ScandName] and seq 0
// always return it.
//
// Serving journal requests MUST NOT log at the level of these logs or above
// on success: otherwise, each request writes new logs, which wake up the next
// request of a client following these logs, forever.
func (sx *State) ScandWriter() io.Writer {
	return sx.scand
}

// JobWriter returns a new [*Buffer] recording the events of a single job of the
// workflow named name. It stops recording when the [*Buffer] is closed.
func (sx *State) JobWriter(name string) *Buffer {
	sx.mu.Lock()
	defer sx.mu.Unlock()
	buf := newBuffer(name, sx.p)
	sx.rec[sx.p%historySize] = buf
	sx.p++
	return buf
}

// WorkflowWriter returns the [io.Writer] recording the events of all the runs of
// the workflow named name. Call it once per run, when the run starts.
//
// It writes a newline first, because a canceled run may leave a cut line.
//
// The journal never evicts or closes the returned [io.Writer].
func (sx *State) WorkflowWriter(name string) io.Writer {
	sx.mu.Lock()
	defer sx.mu.Unlock()
	buf, found := sx.workflows[name]
	if !found {
		buf = newBuffer(name, 0)
		sx.workflows[name] = buf
	}
	buf.Write([]byte("\n"))
	return buf
}

// LookupWorkflowBuffer returns the [*Buffer] containing the events of all the runs
// of the given workflow. It returns false when the workflow did not run yet.
//
// With [ScandName], it returns the logs of `sonda-scand`.
func (sx *State) LookupWorkflowBuffer(name string) (*Buffer, bool) {
	if name == ScandName {
		return sx.scand, true
	}
	sx.mu.Lock()
	defer sx.mu.Unlock()
	buf, found := sx.workflows[name]
	return buf, found
}

// Lookup returns the newest [*Buffer] for the given workflow.
//
// With [ScandName], it returns the logs of `sonda-scand`.
func (sx *State) Lookup(name string) (*Buffer, bool) {
	if name == ScandName {
		return sx.scand, true
	}
	sx.mu.Lock()
	defer sx.mu.Unlock()
	var buf *Buffer
	for _, entry := range sx.rec {
		if entry == nil || entry.name != name {
			continue
		}
		if buf == nil || buf.seq < entry.seq {
			buf = entry
		}
	}
	return buf, buf != nil
}

// Get returns the [*Buffer] for the given workflow with the given sequence
// number, also when a newer one exists. It returns false when the journal no
// longer remembers the run, or when the run belongs to another workflow.
//
// With [ScandName], it returns the logs of `sonda-scand` when seq is 0.
func (sx *State) Get(name string, seq uint64) (*Buffer, bool) {
	if name == ScandName && seq == 0 {
		return sx.scand, true
	}
	if name == ScandName {
		return nil, false
	}
	sx.mu.Lock()
	defer sx.mu.Unlock()
	buf := sx.rec[seq%historySize]
	if buf == nil || buf.seq != seq || buf.name != name {
		return nil, false
	}
	return buf, true
}

// Buffer buffers the events of a specific workflow run, or the logs
// of `sonda-scand` (see [ScandName]).
type Buffer struct {
	data [bufferSize]byte
	eof  bool
	kick chan struct{}
	mu   sync.Mutex
	name string
	off  uint64
	seq  uint64
}

func newBuffer(name string, seq uint64) *Buffer {
	return &Buffer{
		data: [bufferSize]byte{},
		eof:  false,
		kick: make(chan struct{}),
		mu:   sync.Mutex{},
		name: name,
		off:  0,
		seq:  seq,
	}
}

// Chunk is the result of [*Buffer.Read].
type Chunk struct {
	// Data contains the bytes in [Start, Start+len(Data)), start included, end
	// excluded. It is empty when there are no bytes after the offset.
	Data []byte

	// Start is the offset of the first byte of Data.
	//
	// It is larger than the requested offset when the buffer no longer contains the bytes at
	// the requested offset; the difference is the number of lost bytes.
	Start uint64

	// EOF is true when no more bytes will come after Data.
	EOF bool
}

// ErrOffsetAfterEnd indicates that the offset is after the last written byte.
var ErrOffsetAfterEnd = errors.New("journal: offset after the last written byte")

// Read returns the next Chunk of data starting reading at offset. When there is
// no data to return, it waits for more data to become available until it becomes
// available, there is an EOF, or the context is done.
//
// Possible return values:
//
//  1. nil [*Chunk] and [ErrOffsetAfterEnd] if the client requests an offset that
//     is after the maximum offset we have buffered (buggy client)
//
// 2. nil error and [*Chunk] containing zero data and no EOF (no data yet)
//
// 3. nil error and [*Chunk] containing some data and/or an EOF
//
// Note that when the context is done it returns a [*Chunk] and no error since
// the context being done is integral part to the long polling protocol.
//
// This method is concurrency safe.
func (b *Buffer) Read(ctx context.Context, offset uint64) (*Chunk, error) {
	chunk, kick, err := b.tryRead(offset)
	if err != nil || len(chunk.Data) > 0 || chunk.EOF {
		return chunk, err
	}
	select {
	case <-kick:
		chunk, _, err = b.tryRead(offset)
	case <-ctx.Done():
		// interrupted
	}
	return chunk, err
}

func (b *Buffer) tryRead(offset uint64) (*Chunk, <-chan struct{}, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	// Handle the case where the client is buggy and wants to read too much.
	if offset > b.off {
		return nil, nil, ErrOffsetAfterEnd
	}

	// The buffer contains the last bufferSize bytes at most.
	oldest := uint64(0)
	if b.off > bufferSize {
		oldest = b.off - bufferSize
	}
	start := max(offset, oldest)

	//
	// Copy the bytes in [start, b.off): first up to the end of the array, then
	// the part that wrapped around, which may be empty.
	//
	// Example:
	//
	//     <written> = A B C D E F G H I J K
	//     bufferSize = 8
	//     b.off = 11
	//     b.data = I J K D E F G H
	//
	//     offset = 0
	//
	//     oldest = if 11 > 8 { 11 - 8 } else { 0 } = 3
	//     start = max(0, 3) = 3
	//
	//     n = 11 - 3 = 8
	//     index = 3 % 8 = 3
	//     first = min(8, 8 - 3) = 5
	//
	//     append(_, b.data[3:3+5]) /* D E F G H */
	//     append(_, b.data[:8-5])  /* I J K */
	//
	//     Chunk{Data: D E F G H I J K, Start: 3, EOF: false}
	//
	//     /* Therefore: */
	//     nextOffset = len(Data) + Start = 11
	//     missed = 3 /* A B C */
	//
	n := b.off - start // at most bufferSize because start >= oldest
	index := start % bufferSize
	first := min(n, bufferSize-index)
	data := make([]byte, 0, n)
	data = append(data, b.data[index:index+first]...)
	data = append(data, b.data[:n-first]...)

	// We read the channel with the lock held, so that the caller cannot
	// miss a Write or Close that happens after we return.
	return &Chunk{Data: data, Start: start, EOF: b.eof}, b.kick, nil
}

// WorkflowName returns the [*Buffer] workflow name.
//
// This method is concurrency safe.
func (b *Buffer) WorkflowName() string {
	return b.name // immutable after construction
}

// Seq returns the [*Buffer] sequence number.
//
// This method is concurrency safe.
func (b *Buffer) Seq() uint64 {
	return b.seq // immutable after construction
}

var _ io.WriteCloser = &Buffer{}

// Close marks the [*Buffer] as closed and stops buffering event bytes.
//
// This method is concurrency safe.
func (b *Buffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.eof = true
	close(b.kick)
	b.kick = make(chan struct{})
	return nil
}

// Write possibly buffers the given data into the [*Buffer] unless it has been closed.
//
// This method is concurrency safe.
func (b *Buffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.eof {
		return len(data), nil
	}
	if len(data) > 0 {
		b.updateLocked(data)
		close(b.kick)
		b.kick = make(chan struct{})
	}
	return len(data), nil
}

func (b *Buffer) updateLocked(data []byte) {
	for len(data) > 0 {
		n := copy(b.data[b.off%bufferSize:bufferSize], data)
		b.off += uint64(n)
		data = data[n:]
	}
}
