// SPDX-License-Identifier: GPL-3.0-or-later

// Package spool stores measurement results as spans on the file system.
//
// A span is a directory containing named, gzip-compressed entities:
//
//	<root>/<dataType>/<id[0:4]>/<id[4]>/<id[5]>/<id>/<entity>.gz
//
// where <id> is a [SpanUUID]. Because a [SpanUUID] is a UUIDv7, the shard
// directories group spans by creation time.
//
// A writer creates a [TempSpanDir], whose path has a ".tmp" suffix, writes the
// entities, and calls [TempSpanDir.Publish] to rename the directory to its final
// path. Readers open only final paths, so they do not see unpublished spans.
// [RootDir.GarbageCollect] removes spans, published or not, older than a cutoff.
//
// The API exposes span IDs and entity names, not paths. We keep this shape on
// purpose, so that a different backing store could implement the same API.
//
// In sonda, sonda-scand writes spans and removes old ones, and sonda-etld
// reads them.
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
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/gzipx"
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

// RootDir is the root directory of the spool.
//
// Use [NewRootDir] to construct.
type RootDir struct {
	env  *testable.Environ
	path string
}

// NewRootDir returns a new [*RootDir] for the given path.
//
// This function does not create directories: [DataTypeDir.CreateTempSpanDir]
// creates them on demand. It fails only if path cannot be made absolute.
func NewRootDir(env *testable.Environ, path string) (*RootDir, error) {
	path, err := env.Abs(path)
	if err != nil {
		return nil, err
	}
	root := &RootDir{env: env, path: path}
	return root, nil
}

// GarbageCollect removes the span directories, published or not, whose
// [SpanUUID] creation time is before cutoff. It also removes the shard
// directories that become empty. It logs errors and continues.
func (d *RootDir) GarbageCollect(cutoff time.Time, logger SLogger) {
	entries, err := d.env.ReadDir(d.path)
	if err != nil {
		logger.Warn(
			"env.ReadDir",
			slog.Any("err", err),
			slog.String("path", d.path),
		)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			logger.Warn(
				"unexpectedDirEntry",
				slog.String("entryName", entry.Name()),
				slog.Uint64("entryType", uint64(entry.Type())),
				slog.String("path", d.path),
			)
			continue // not created by us
		}

		d.gcWalkShard(cutoff, logger, filepath.Join(d.path, entry.Name()), 3)
	}
}

func (d *RootDir) gcWalkShard(cutoff time.Time, logger SLogger, path string, z int) {
	entries, err := d.env.ReadDir(path)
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
			_ = d.env.Remove(child) // succeeds only if the directory is empty
		} else {
			d.gcMaybeRemoveSpan(cutoff, logger, entry.Name(), path)
		}
	}
}

func (d *RootDir) gcMaybeRemoveSpan(cutoff time.Time, logger SLogger, name, parent string) {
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
	if err := d.env.RemoveAll(spanPath); err != nil {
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
// [DataTypeDir.CreateTempSpanDir] creates directories on demand. Because the
// previous operations do not access the file system, errors such as permission
// denied surface only there.
//
// [DataTypeDir.OpenSpanDir] does not access the file system: see [SpanDir].
type DataTypeDir struct {
	env  *testable.Environ
	name string
	path string
}

// NewDataTypeDir returns the [*DataTypeDir] for dataType.
//
// It returns an error wrapping [ErrInvalidName] if dataType does not
// match [NamePattern]. It does not access the file system.
func (d *RootDir) NewDataTypeDir(dataType string) (*DataTypeDir, error) {
	if err := ValidateName(dataType); err != nil {
		return nil, err
	}
	dpath := filepath.Join(d.path, dataType)
	return &DataTypeDir{d.env, dataType, dpath}, nil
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
type TempSpanDir struct {
	closers     closepool.Pool
	env         *testable.Environ
	publishPath string
	spanID      string
	tmpPath     string
}

// CreateTempSpanDir creates a [*TempSpanDir] with a new [SpanUUID],
// creating the root, data type, and shard directories if needed.
func (d *DataTypeDir) CreateTempSpanDir() (*TempSpanDir, error) {
	spanID := NewSpanUUID().String()
	publishPath := joinSpanDirPath(d.path, spanID)
	tmpPath := joinTempSpanDirPath(d.path, spanID)

	// Note: this also creates the root, data type, and shard directories if needed.
	if err := d.env.MkdirAll(tmpPath, dirMode); err != nil {
		return nil, err
	}
	tsd := &TempSpanDir{
		closers:     closepool.Pool{},
		env:         d.env,
		publishPath: publishPath,
		spanID:      spanID,
		tmpPath:     tmpPath,
	}
	return tsd, nil
}

// Close closes all the entities.
//
// This method does not remove the temporary span directory. On success,
// [TempSpanDir.Publish] renames it. On failure, [RootDir.GarbageCollect]
// eventually removes it.
func (d *TempSpanDir) Close() error {
	return d.closers.Close()
}

// CreateEntity creates the named entity and returns a writer that
// compresses into it using gzip.
//
// It returns an error wrapping [ErrInvalidName] if name does not match
// [NamePattern], and an error if the entity already exists. After
// [TempSpanDir.Close] or [TempSpanDir.Publish], writes fail.
func (d *TempSpanDir) CreateEntity(name string) (io.Writer, error) {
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

// ID returns the span ID.
func (d *TempSpanDir) ID() string {
	return d.spanID
}

// Publish closes all the entities and renames the temporary span
// directory to its final path, where [DataTypeDir.OpenSpanDir] finds it.
func (d *TempSpanDir) Publish() error {
	if err := d.Close(); err != nil {
		return err
	}
	return d.env.Rename(d.tmpPath, d.publishPath)
}

// SpanDir is a published span directory containing named entities.
//
// Because [DataTypeDir.OpenSpanDir] does not access the file system, a
// missing span surfaces in [SpanDir.OpenEntity] as an error wrapping
// [fs.ErrNotExist], which you can detect using [errors.Is].
type SpanDir struct {
	env      *testable.Environ
	dataType string
	spanID   SpanUUID
	path     string
}

// OpenSpanDir returns the [*SpanDir] for spanID.
//
// It returns an error wrapping [ErrInvalidSpanUUID] if spanID is not a
// valid [SpanUUID]. It does not access the file system.
func (d *DataTypeDir) OpenSpanDir(spanID string) (*SpanDir, error) {
	parsed, err := ParseSpanUUID(spanID)
	if err != nil {
		return nil, err
	}
	sd := &SpanDir{
		env:      d.env,
		dataType: d.name,
		path:     joinSpanDirPath(d.path, parsed.String()), // make sure we normalize the UUID
		spanID:   parsed,
	}
	return sd, nil
}

// Created returns the creation time stored in the span ID.
func (d *SpanDir) Created() time.Time {
	return d.spanID.CreationTime()
}

// DataType returns the data type name.
func (d *SpanDir) DataType() string {
	return d.dataType
}

// ID returns the span ID in canonical form.
func (d *SpanDir) ID() string {
	return d.spanID.String()
}

// OpenEntity opens the named entity and returns a reader that
// decompresses it.
//
// It returns an error wrapping [ErrInvalidName] if name does not
// match [NamePattern].
func (d *SpanDir) OpenEntity(name string) (io.ReadCloser, error) {
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	return gzipx.OpenReadCloser(d.env, filepath.Join(d.path, name+".gz"))
}

// SpanUUID is a span ID: a UUIDv7 whose timestamp is the span creation time.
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
func CreateTempSpanDir(rootDir *RootDir, dataType string) (*TempSpanDir, error) {
	dataTypeDir, err := rootDir.NewDataTypeDir(dataType)
	if err != nil {
		return nil, err
	}
	return dataTypeDir.CreateTempSpanDir()
}

// OpenSpanDir is a convenience function to open a [SpanDir].
func OpenSpanDir(rootDir *RootDir, dataType, spanID string) (*SpanDir, error) {
	dataTypeDir, err := rootDir.NewDataTypeDir(dataType)
	if err != nil {
		return nil, err
	}
	return dataTypeDir.OpenSpanDir(spanID)
}
