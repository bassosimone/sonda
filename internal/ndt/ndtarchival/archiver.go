// SPDX-License-Identifier: GPL-3.0-or-later

package ndtarchival

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Archiver saves [*Result] into a spool directory.
//
// The zero value is ready to use and does not save anything.
//
// The file path follows m-lab/ndt-server, except that we also include the role:
//
//	<Dir>/ndt7/YYYY/MM/DD/ndt7-<test>-<role>-<YYYYMMDDTHHMMSS.nnnnnnnnnZ>[.<uuid>].json
//
// where the timestamp is the [*Result] StartTime and we omit the UUID when unknown.
type Archiver struct {
	// Dir is the spool directory. If empty, we do not save anything.
	Dir string

	// Role is either "client" or "server".
	Role string
}

// Archive saves the given result for the given test (e.g., "download").
//
// We write into a temporary file and then rename, such that readers of
// the spool directory never see partially written files.
func (a *Archiver) Archive(test string, r *Result) error {
	if a.Dir == "" {
		return nil
	}
	start := r.StartTime.UTC()
	dir := filepath.Join(a.Dir, "ndt7", start.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	name := "ndt7-" + test + "-" + a.Role + "-" + start.Format("20060102T150405.000000000Z")
	if uuid := r.uuid(); uuid != "" {
		name += "." + uuid
	}
	name += ".json"

	fp, err := os.CreateTemp(dir, ".ndt7-*.json")
	if err != nil {
		return err
	}
	if err := errors.Join(json.NewEncoder(fp).Encode(r), fp.Close()); err != nil {
		os.Remove(fp.Name())
		return err
	}
	if err := os.Rename(fp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(fp.Name())
		return err
	}
	return nil
}

// uuid returns the UUID of the subtest, if any.
func (r *Result) uuid() string {
	switch {
	case r.Download != nil:
		return r.Download.UUID
	case r.Upload != nil:
		return r.Upload.UUID
	default:
		return ""
	}
}
