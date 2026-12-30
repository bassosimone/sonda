// SPDX-License-Identifier: GPL-3.0-or-later

package workflows

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/bassosimone/runtimex"
)

// State is the state of a workflow that its definition does not contain.
//
// The zero value is the state of a disabled workflow that never ran.
type State struct {
	Enabled bool      `json:"enabled"`
	LastRun time.Time `json:"lastRun"`
	NextRun time.Time `json:"nextRun"`
}

// errCorruptState indicates that we cannot parse a state file.
var errCorruptState = errors.New("corrupt state file")

// ReadState reads the state of a workflow. It returns the zero [State] and no
// error when there is no state file, and the zero [State] and an error when it
// cannot read or parse the file.
func (s *Store) ReadState(name string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readState(name)
}

// UpdateState reads the state of a workflow, calls fn to modify it, and
// writes it to disk. It replaces a corrupt state file.
//
// We hold a lock while calling fn, which must not block or use the [*Store].
func (s *Store) UpdateState(name string, fn func(state *State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.readState(name)
	if err != nil && !errors.Is(err, errCorruptState) {
		return err
	}
	fn(&state)
	return s.writeState(name, state)
}

func (s *Store) readState(name string) (State, error) {
	path := s.statePath(name)
	data, err := s.env.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("%w: %s: %w", errCorruptState, path, err)
	}
	return state, nil
}

// writeState writes a temporary file and renames it, so that a reader
// never sees partial content.
func (s *Store) writeState(name string, state State) error {
	path := s.statePath(name)
	if err := s.env.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return err
	}
	data := runtimex.PanicOnError1(json.Marshal(state))
	tmpPath := path + ".tmp"
	if err := s.env.WriteFile(tmpPath, data, 0640); err != nil {
		return err
	}
	return s.env.Rename(tmpPath, path)
}

// statePath returns the path of the state file, whose name does not
// include the `.yml` suffix.
func (s *Store) statePath(name string) string {
	return filepath.Join(s.stateDir, "state", strings.TrimSuffix(name, ".yml"))
}
