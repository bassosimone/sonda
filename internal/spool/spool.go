// SPDX-License-Identifier: GPL-3.0-or-later

// Package spool implements the spool management API.
package spool

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/bassosimone/closepool"
	"github.com/bassosimone/sonda/internal/gzipx"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/google/uuid"
)

// dirMode is the file mode for directories.
const dirMode = 0750

// fileMode is the file mode for files.
const fileMode = 0640

// joinSpanDirPath returns the [SpanDir] path.
func joinSpanDirPath(parent, spanID string) string {
	return filepath.Join(parent, spanID[:4], spanID[4:5], spanID[5:6], spanID)
}

// joinTempSpanDirPath returns the [TempSpanDir] path.
func joinTempSpanDirPath(parent, spanID string) string {
	return joinSpanDirPath(parent, spanID) + ".tmp"
}

// SLogger abstracts the [*slog.Logger] behavior for testing.
type SLogger interface {
	Debug(msg string, args ...any)
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
}

// RootDir models the root directory of the spool.
//
// [RootDir.GarbageCollect] removes [SpanDir] older than the given cutoff time.
//
// [RootDir.NewDataTypeDir] is a lazy operation that only validates whether
// the given name is OK but does not otherwise modify the state (e.g. when the
// backing store is the file system, it does not create directories).
type RootDir interface {
	NewDataTypeDir(dataType string) (DataTypeDir, error)
	GarbageCollect(cutoff time.Time, logger SLogger)
}

// rootDir models the root directory of the spool.
type rootDir struct {
	Env  *testable.Environ
	Path string
}

var _ RootDir = &rootDir{}

// NewRootDir constructs a new [RootDir] using the file system as a backing store.
//
// This operation is lazy: directories are created on demand. The only possible failure
// mode is that we fail to transform the given path into an absolute path.
func NewRootDir(env *testable.Environ, path string) (RootDir, error) {
	path, err := env.Abs(path)
	if err != nil {
		return nil, err
	}
	root := &rootDir{Env: env, Path: path}
	return root, nil
}

// GarbageCollect implements [RootDir].
func (d *rootDir) GarbageCollect(cutoff time.Time, logger SLogger) {
	entries, err := d.Env.ReadDir(d.Path)
	if err != nil {
		logger.Warn(
			"env.ReadDir",
			slog.Any("err", err),
			slog.String("path", d.Path),
		)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			logger.Warn(
				"unexpectedDirEntry",
				slog.String("entryName", entry.Name()),
				slog.Uint64("entryType", uint64(entry.Type())),
				slog.String("path", d.Path),
			)
			continue // not created by us
		}

		d.gcWalkShard(cutoff, logger, filepath.Join(d.Path, entry.Name()), 3)
	}
}

func (d *rootDir) gcWalkShard(cutoff time.Time, logger SLogger, path string, z int) {
	entries, err := d.Env.ReadDir(path)
	if err != nil {
		logger.Warn(
			"env.ReadDir",
			slog.Any("err", err),
			slog.String("path", path),
		)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			logger.Warn(
				"unexpectedDirEntry",
				slog.String("entryName", entry.Name()),
				slog.Uint64("entryType", uint64(entry.Type())),
				slog.String("path", path),
			)
			continue // not created by us
		}

		if z > 0 {
			child := filepath.Join(path, entry.Name())
			d.gcWalkShard(cutoff, logger, child, z-1)
			_ = d.Env.Remove(child) // succeeds only if the directory is empty
		} else {
			d.gcMaybeRemoveSpan(cutoff, logger, entry.Name(), path)
		}
	}
}

func (d *rootDir) gcMaybeRemoveSpan(cutoff time.Time, logger SLogger, name, parent string) {
	// Make sure we gc ".tmp" entries as well by removing the optional `.tmp` suffix.
	candidateSpanID := strings.TrimSuffix(name, ".tmp")
	spanID, err := ParseSpanUUID(candidateSpanID)
	if err != nil {
		logger.Warn(
			"parseSpanID",
			slog.String("candidateSpanID", candidateSpanID),
			slog.Any("err", err),
			slog.String("name", name),
			slog.String("path", parent),
		)
		return
	}

	// Determine whether this span directory is too new to remove.
	creationTime := spanID.CreationTime()
	if !creationTime.Before(cutoff) {
		logger.Debug(
			"spanDirTooNew",
			slog.Time("creationTime", creationTime),
			slog.Time("cutoff", cutoff),
			slog.String("name", name),
			slog.String("path", parent),
		)
		return
	}

	// Recursively remove the span directory entry.
	spanPath := filepath.Join(parent, name)
	if err := d.Env.RemoveAll(spanPath); err != nil {
		logger.Warn(
			"env.RemoveAll",
			slog.Any("err", err),
			slog.String("path", spanPath),
		)
		return
	}
	logger.Info(
		"removedSpanDir",
		slog.String("path", spanPath),
	)
}

// DataTypeDir models a data type directory inside the spool.
//
// Use [DataTypeDir.CreateTempSpanDir] to create a temporary span directory
// [TempSpanDir] in which to write named entities.
//
// Once a [TempSpanDir] has been published using [TempSpanDir.Publish], it becomes
// possible to open it as a [SpanDir] using [DataTypeDir.OpenSpanDir].
//
// Typical implementations will create persistent state (e.g. directories) on
// demand in [DataTypeDir.CreateTempSpanDir]. A permission denied error when
// using a file-system-based backend will thus only surface when executing
// this operation, since previous operations are lazy.
//
// Note that [DataTypeDir.OpenSpanDir] may be a lazy operation that does not
// check its backing store until you try to open resources.
type DataTypeDir interface {
	CreateTempSpanDir() (TempSpanDir, error)
	OpenSpanDir(spanID string) (SpanDir, error)
}

type dataTypeDir struct {
	env  *testable.Environ
	name string
	path string
}

var _ DataTypeDir = &dataTypeDir{}

// NewDataTypeDir implements [RootDir].
func (d *rootDir) NewDataTypeDir(dataType string) (DataTypeDir, error) {
	if err := ValidateName(dataType); err != nil {
		return nil, err
	}
	dpath := filepath.Join(d.Path, dataType)
	return &dataTypeDir{d.Env, dataType, dpath}, nil
}

// TempSpanDir is a temporary span directory that allows you to obtain
// writable entities for saving measurement results.
//
// Use [TempSpanDir.CreateEntity] to obtain an [io.Writer] for
// writing into a named entity within the [TempSpanDir]. The resources
// associated with such an entity (typically open files) will be
// closed by [TempSpanDir.Publish] or [TempSpanDir.Close]: the first
// invoked method will close all files and prevent further writes.
//
// The [TempSpanDir.Publish] should be used on success and makes the
// [TempSpanDir] a proper [SpanDir] accessible by other callers using
// typically the [DataTypeDir.OpenSpanDir] method.
//
// The [TempSpanDir.Close] should be a deferred call to ensure we
// do not leak open resources on the error paths.
type TempSpanDir interface {
	Close() error
	ID() string
	CreateEntity(name string) (io.Writer, error)
	Publish() error
}

type tempSpanDir struct {
	closers     closepool.Pool
	env         *testable.Environ
	publishPath string
	spanID      string
	tmpPath     string
}

var _ TempSpanDir = &tempSpanDir{}

// CreateTempSpanDir implements [DataTypeDir].
func (d *dataTypeDir) CreateTempSpanDir() (TempSpanDir, error) {
	spanID := NewSpanUUID().String()
	publishPath := joinSpanDirPath(d.path, spanID)
	tmpPath := joinTempSpanDirPath(d.path, spanID)

	// Note: this also creates the root, data type, and shard directories if needed.
	if err := d.env.MkdirAll(tmpPath, dirMode); err != nil {
		return nil, err
	}
	tsd := &tempSpanDir{
		closers:     closepool.Pool{},
		env:         d.env,
		publishPath: publishPath,
		spanID:      spanID,
		tmpPath:     tmpPath,
	}
	return tsd, nil
}

// Close implements [TempSpanDir].
//
// This method does not remove the temporary span directory. On success, it is
// renamed to the actual span directory. On failure, it is assumed that garbage
// collection will eventually take care of it.
func (d *tempSpanDir) Close() error {
	return d.closers.Close()
}

// CreateEntity implements [TempSpanDir].
func (d *tempSpanDir) CreateEntity(name string) (io.Writer, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	openFlags := os.O_CREATE | os.O_EXCL | os.O_WRONLY
	filep, err := d.env.OpenFile(filepath.Join(d.tmpPath, name+".gz"), openFlags, fileMode)
	if err != nil {
		return nil, err
	}
	d.closers.Add(filep)
	gzWriteCloser := gzipx.NewLockedWriteCloser(filep)
	d.closers.Add(gzWriteCloser)
	return gzWriteCloser, nil
}

// ID implements [TempSpanDir].
func (d *tempSpanDir) ID() string {
	return d.spanID
}

// Publish implements [TempSpanDir].
func (d *tempSpanDir) Publish() error {
	if err := d.Close(); err != nil {
		return err
	}
	return d.env.Rename(d.tmpPath, d.publishPath)
}

// SpanDir is a span directory containing named measurement entities.
//
// If [DataTypeDir.OpenSpanDir] is a lazy operation, errors caused by missing
// state surface in [SpanDir.OpenEntity] as [fs.ErrNotExist] errors that one
// may detect using the [errors.Is] functionality.
type SpanDir interface {
	Created() time.Time
	DataType() string
	ID() string
	OpenEntity(name string) (io.ReadCloser, error)
}

type spanDir struct {
	env      *testable.Environ
	dataType string
	spanID   SpanUUID
	path     string
}

var _ SpanDir = &spanDir{}

// OpenSpanDir implements [DataTypeDir].
func (d *dataTypeDir) OpenSpanDir(spanID string) (SpanDir, error) {
	parsed, err := ParseSpanUUID(spanID)
	if err != nil {
		return nil, err
	}
	sd := &spanDir{
		env:      d.env,
		dataType: d.name,
		path:     joinSpanDirPath(d.path, parsed.String()), // make sure we normalize the UUID
		spanID:   parsed,
	}
	return sd, nil
}

// Created implements [SpanDir].
func (d *spanDir) Created() time.Time {
	return d.spanID.CreationTime()
}

// DataType implements [SpanDir].
func (d *spanDir) DataType() string {
	return d.dataType
}

// ID implements [SpanDir].
func (d *spanDir) ID() string {
	return d.spanID.String()
}

// OpenEntity implements [SpanDir].
func (d *spanDir) OpenEntity(name string) (io.ReadCloser, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	return gzipx.OpenReadCloser(d.env, filepath.Join(d.path, name+".gz"))
}

// SpanUUID is the type modeling a specific spanID.
type SpanUUID uuid.UUID

// NewSpanUUID constructs and returns a new [SpanUUID].
func NewSpanUUID() SpanUUID {
	return SpanUUID(uuid.Must(uuid.NewV7()))
}

// CreationTime returns the creation time of the given [SpanUUID].
func (su SpanUUID) CreationTime() time.Time {
	sec, nsec := uuid.UUID(su).Time().UnixTime()
	return time.Unix(sec, nsec)
}

// String returns the canonical string representation of the given [SpanUUID].
func (su SpanUUID) String() string {
	return uuid.UUID(su).String()
}

// ErrInvalidSpanUUID indicates that a [SpanUUID] is invalid.
var ErrInvalidSpanUUID = errors.New("invalid SpanUUID")

// ParseSpanUUID parses a [SpanUUID] from string.
func ParseSpanUUID(value string) (SpanUUID, error) {
	spanID, err := uuid.Parse(value)
	if err != nil {
		return SpanUUID{}, fmt.Errorf("%w %q: %w", ErrInvalidSpanUUID, value, err)
	}
	if spanID.Version() != 7 {
		return SpanUUID{}, fmt.Errorf("%w %q: invalid UUID version", ErrInvalidSpanUUID, value)
	}
	return SpanUUID(spanID), nil
}

// NamePattern is the pattern that dataType and entity names must match.
const NamePattern = `^[a-zA-Z][a-zA-Z0-9_.-]*$`

// ErrInvalidName indicates that a name does not match [NamePattern].
var ErrInvalidName = errors.New("invalid name")

var nameRe = regexp.MustCompile(NamePattern)

// ValidateName validates a dataType or entity name.
func ValidateName(name string) error {
	if !nameRe.MatchString(name) {
		return fmt.Errorf("%w: expected %q, got %q", ErrInvalidName, NamePattern, name)
	}
	return nil
}

// CreateTempSpanDir is a convenience function to create a [TempSpanDir].
func CreateTempSpanDir(rootDir RootDir, dataType string) (TempSpanDir, error) {
	dataTypeDir, err := rootDir.NewDataTypeDir(dataType)
	if err != nil {
		return nil, err
	}
	return dataTypeDir.CreateTempSpanDir()
}

// OpenSpanDir is a convenience function to open a [SpanDir].
func OpenSpanDir(rootDir RootDir, dataType, spanID string) (SpanDir, error) {
	dataTypeDir, err := rootDir.NewDataTypeDir(dataType)
	if err != nil {
		return nil, err
	}
	return dataTypeDir.OpenSpanDir(spanID)
}
