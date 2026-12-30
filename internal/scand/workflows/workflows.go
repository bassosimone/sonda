// SPDX-License-Identifier: GPL-3.0-or-later

// Package workflows gives access to the workflows on disk.
package workflows

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/actions"
)

// Store gives access to the workflows on disk.
//
// The name of a workflow is its file name without the `.yml` suffix (e.g., `ndt`).
//
// Construct using [NewStore]. The methods are concurrency safe.
type Store struct {
	dirs     []string
	env      *testable.Environ
	mu       sync.Mutex // protects the state files
	stateDir string
}

// NewStore creates a [*Store] reading the `*.yml` files in the given
// directories. When a file name appears in more than one directory, the
// file in the last directory wins. We ignore the hidden files, so a name
// is never empty, `.`, or `..`.
//
// The state files are in the `state` directory inside stateDir. Use a single
// [*Store] for each stateDir, because its lock protects them.
func NewStore(env *testable.Environ, stateDir string, dirs ...string) *Store {
	return &Store{dirs: dirs, env: env, mu: sync.Mutex{}, stateDir: stateDir}
}

// List returns the sorted names of the workflows. It does not check
// whether their files are valid.
//
// It skips, with a warning, each directory that does not exist.
func (s *Store) List(logger *slog.Logger) ([]string, error) {
	paths, err := s.findPaths(logger)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(paths)), nil
}

// Contains returns whether the workflow exists.
func (s *Store) Contains(name string) (bool, error) {
	paths, err := s.findPaths(slog.New(slog.DiscardHandler))
	if err != nil {
		return false, err
	}
	_, found := paths[name]
	return found, nil
}

// ReadSpec reads the definition of a workflow.
func (s *Store) ReadSpec(name string) (*actions.WorkflowSpec, error) {
	paths, err := s.findPaths(slog.New(slog.DiscardHandler))
	if err != nil {
		return nil, err
	}
	path, found := paths[name]
	if !found {
		return nil, fmt.Errorf("no such workflow: %q", name)
	}
	spec, err := actions.LoadWorkflowSpec(s.env, path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return spec, nil
}

// findPaths maps the name of each workflow to the path of its file.
func (s *Store) findPaths(logger *slog.Logger) (map[string]string, error) {
	paths := map[string]string{}
	for _, dir := range s.dirs {
		entries, err := s.env.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			logger.Warn("reading workflow dir", slog.Any("err", err), slog.String("path", dir))
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, dentry := range entries {
			name, ok := strings.CutSuffix(dentry.Name(), ".yml")
			if !ok || dentry.IsDir() || strings.HasPrefix(dentry.Name(), ".") {
				continue
			}
			paths[name] = filepath.Join(dir, dentry.Name())
		}
	}
	return paths, nil
}
