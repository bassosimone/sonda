// SPDX-License-Identifier: GPL-3.0-or-later

// Package config allows reading the default config file.
package config

import (
	"encoding"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/bassosimone/sonda/internal/spool"
	"github.com/bassosimone/sonda/internal/testable"
)

// DefaultConfigFilePath returns the default config file path.
//
// If `SONDA_ETC_PATH` is empty, we return the empty string; otherwise, we
// return `$SONDA_ETC_PATH/config.toml` (or a portable equivalent).
func DefaultConfigFilePath(env *testable.Environ) string {
	etcPath := env.Getenv("SONDA_ETC_PATH")
	if etcPath == "" {
		return ""
	}
	return filepath.Join(etcPath, "config.toml")
}

// ScanSchedulerState is the scheduler state used by `sonda-scan`
//
// Not configurable: it must match the value in `sonda-scan.service`.
const ScanSchedulerState = "/var/lib/sonda/scan/sched.json"

// MeasuredRuntimeDir is the `sonda-measured` runtime directory.
//
// Not configurable: it must match the value in `sonda-measured.service`.
const MeasuredRuntimeDir = "/run/sonda/measured"

// MeasuredPtnopSocketName is the ptnop socket name inside [MeasuredRuntimeDir].
const MeasuredPtnopSocketName = "ptnop.sock"

// EtldRuntimeDir is the `sonda-etld` runtime directory.
//
// Not configurable: it must match the value in `sonda-etld.service`.
const EtldRuntimeDir = "/run/sonda/etld"

// EtldIngestSocketPath returns the path of the dataType ingest socket inside
// runtimeDir (e.g., `/run/sonda/etld/ptnop-ingest.sock`).
//
// Returns an error if dataType does not match [spool.NamePattern], which
// prevents dataType from selecting a path outside runtimeDir.
func EtldIngestSocketPath(runtimeDir, dataType string) (string, error) {
	return etldSocketPath(runtimeDir, dataType, "ingest")
}

// EtldMetricsSocketPath is like [EtldIngestSocketPath] for the metrics socket
// (e.g., `/run/sonda/etld/ptnop-metrics.sock`).
func EtldMetricsSocketPath(runtimeDir, dataType string) (string, error) {
	return etldSocketPath(runtimeDir, dataType, "metrics")
}

// etldSocketPath returns `$runtimeDir/$dataType-$service.sock` after validating dataType.
func etldSocketPath(runtimeDir, dataType, service string) (string, error) {
	if err := spool.ValidateName(dataType); err != nil {
		return "", err
	}
	return filepath.Join(runtimeDir, dataType+"-"+service+".sock"), nil
}

// ArchiveDir is the top-level archive directory.
//
// Not configurable: `tmpfiles.d` creates it and `sonda-etl-ptnop-archive.service`
// lists it in `ReadWritePaths=`. To relocate it, use a bind mount or a symlink.
const ArchiveDir = "/var/lib/sonda/archive"

// SpoolDir is the top-level spool directory.
//
// Not configurable: `tmpfiles.d` creates it, `postrm` removes it, and the
// units list it in `ReadWritePaths=`. To relocate it, use a bind mount or
// a symlink.
const SpoolDir = "/var/spool/sonda"

// RunDir is the top-level run directory.
//
// Not configurable: it is hardcoded in the `tmpfiles.d` config.
const RunDir = "/run/sonda"

// Duration is the type used to parse [time.Duration] safely. The decoder we use
// allows representing [time.Duration] as either integer or string, which leads to
// ambiguity and surprises; e.g., "6" meaning 6 nanoseconds not 6 hours. So, we
// define this intermediate type to prevent this source of ambiguity.
type Duration time.Duration

// Ensure that [Duration] implements [encoding.TextUnmarshaler].
var _ encoding.TextUnmarshaler = (*Duration)(nil)

// UnmarshalText implements [encoding.TextUnmarshaler].
func (d *Duration) UnmarshalText(text []byte) error {
	pv, err := time.ParseDuration(string(text))
	if err != nil {
		return err
	}
	if pv < 0 {
		return fmt.Errorf("expected zero or positive duration; got %v", pv)
	}
	*d = Duration(pv)
	return nil
}

// Settings contains `sonda` settings.
type Settings struct {
	Archive Archive `toml:"archive"`
	Spool   Spool   `toml:"spool"`
}

// Archive contains the archive settings.
type Archive struct {
	Ptnop ArchivePtnop `toml:"ptnop"`
}

// ArchivePtnop contains `sonda-etl-ptnop-archive` settings.
type ArchivePtnop struct {
	// MaxDays is the number of days to keep. Zero means forever.
	MaxDays int `toml:"max-days"`
}

// Spool contains settings for the spool commands (e.g., `sonda-spool-gc`).
type Spool struct {
	GC SpoolGC `toml:"gc"`
}

// SpoolGC contains `sonda-spool-gc` settings.
type SpoolGC struct {
	MaxAge Duration `toml:"max-age"`
}

// Defaults returns the default [*Settings].
func Defaults() *Settings {
	return &Settings{
		Archive: Archive{
			Ptnop: ArchivePtnop{
				MaxDays: 90,
			},
		},
		Spool: Spool{
			GC: SpoolGC{
				MaxAge: Duration(6 * time.Hour),
			},
		},
	}
}

// ReadInto reads the settings from the given config file path and stores them into the given
// [*Settings], which may have been previously initialized or customized. Typically, you
// create default [*Settings] using [Defaults] and then you modify them using this function,
// but YMMV. If the configuration file does not exist, we tolerate it and return nil.
func ReadInto(env *testable.Environ, path string, cfg *Settings) error {
	// Open the config file.
	filep, err := env.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // tolerate this error condition as documented
		}
		return fmt.Errorf("config: load error: %w", err)
	}
	defer filep.Close()

	// Parse the config file.
	decoder := toml.NewDecoder(filep)
	meta, err := decoder.Decode(cfg)
	if err != nil {
		return fmt.Errorf("config: parse error: %w", err)
	}

	// Reject the file if we have undecoded tags.
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return fmt.Errorf("config: validation error: unknown keys: %v", undecoded)
	}
	return nil
}

// ReadDefaultsInto is like [ReadInto] but reads from the path returned by
// [DefaultConfigFilePath], if not empty, and otherwise does nothing.
func ReadDefaultsInto(env *testable.Environ, cfg *Settings) error {
	configPath := DefaultConfigFilePath(env)
	if configPath == "" {
		return nil
	}
	return ReadInto(env, configPath, cfg)
}
