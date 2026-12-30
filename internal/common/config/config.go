// SPDX-License-Identifier: GPL-3.0-or-later

// Package config allows reading the default config file.
package config

import (
	"encoding"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/bassosimone/sonda/internal/common/testable"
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

// ScanStateDir is the `sonda-scand` state directory.
//
// Not configurable: it must match the value in `sonda-scand.service`.
const ScanStateDir = "/var/lib/sonda/scan"

// MeasuredRuntimeDir is the `sonda-measured` runtime directory.
//
// Not configurable: it must match the value in `sonda-measured.service`.
const MeasuredRuntimeDir = "/run/sonda/measured"

// EtldRuntimeDir is the `sonda-etld` runtime directory.
//
// Not configurable: it must match the value in `sonda-etld.service`.
const EtldRuntimeDir = "/run/sonda/etld"

// ScandRuntimeDir is the `sonda-scand` runtime directory.
//
// Not configurable: it must match the value in `sonda-scand.service`.
const ScandRuntimeDir = "/run/sonda/scand"

// DefaultRunDir returns `$SONDA_RUN_PATH`, or `/run/sonda` when
// `SONDA_RUN_PATH` is empty.
func DefaultRunDir(env *testable.Environ) string {
	runPath := env.Getenv("SONDA_RUN_PATH")
	if runPath == "" {
		return "/run/sonda"
	}
	return runPath
}

// DefaultDataDir returns `$SONDA_DATA_PATH`, or `/usr/share/sonda` when
// `SONDA_DATA_PATH` is empty.
func DefaultDataDir(env *testable.Environ) string {
	dataPath := env.Getenv("SONDA_DATA_PATH")
	if dataPath == "" {
		return "/usr/share/sonda"
	}
	return dataPath
}

// ArchiveDir is the top-level archive directory.
//
// Not configurable: `tmpfiles.d` creates it and `sonda-etld.service`
// lists it in `ReadWritePaths=`. To relocate it, use a bind mount or a symlink.
const ArchiveDir = "/var/lib/sonda/archive"

// SpoolDir is the top-level spool directory.
//
// Not configurable: `tmpfiles.d` creates it, `postrm` removes it, and the
// units list it in `ReadWritePaths=`. To relocate it, use a bind mount or
// a symlink.
const SpoolDir = "/var/spool/sonda"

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
	Metrics Metrics `toml:"metrics"`
	Scan    Scan    `toml:"scan"`
	Spool   Spool   `toml:"spool"`
}

// Archive contains the archive settings.
type Archive struct {
	NDT   ArchiveNDT   `toml:"ndt"`
	Ptnop ArchivePtnop `toml:"ptnop"`
}

// ArchiveNDT contains the `sonda-etld` settings for the ndt archive.
type ArchiveNDT struct {
	// MaxDays is the number of days to keep. Zero means forever.
	MaxDays int `toml:"max-days"`
}

// ArchivePtnop contains the `sonda-etld` settings for the ptnop archive.
type ArchivePtnop struct {
	// MaxDays is the number of days to keep. Zero means forever.
	MaxDays int `toml:"max-days"`
}

// Metrics contains the metrics settings.
type Metrics struct {
	HTTP MetricsHTTP `toml:"http"`
}

// MetricsHTTP contains the `sonda-scand` settings for serving metrics over HTTP.
type MetricsHTTP struct {
	// Address is the TCP address to listen at. Empty means not serving.
	Address string `toml:"address"`
}

// Scan contains the scan settings.
type Scan struct {
	DNS ScanDNS `toml:"dns"`
}

// ScanDNS contains the `sonda-scand` settings for resolving server names.
type ScanDNS struct {
	// Resolvers are the DNS over UDP resolvers to try in order. Never
	// empty after [ReadInto] succeeds.
	Resolvers []netip.AddrPort `toml:"resolvers"`
}

// Spool contains the spool settings.
type Spool struct {
	GC SpoolGC `toml:"gc"`
}

// SpoolGC contains the `sonda-scand` spool garbage collection settings.
type SpoolGC struct {
	MaxAge Duration `toml:"max-age"`
}

// Defaults returns the default [*Settings].
func Defaults() *Settings {
	return &Settings{
		Archive: Archive{
			NDT: ArchiveNDT{
				MaxDays: 90,
			},
			Ptnop: ArchivePtnop{
				MaxDays: 90,
			},
		},
		Scan: Scan{
			DNS: ScanDNS{
				Resolvers: []netip.AddrPort{netip.MustParseAddrPort("8.8.8.8:53")},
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

	// Reject an empty list because we could not resolve any name.
	if len(cfg.Scan.DNS.Resolvers) <= 0 {
		return errors.New("config: validation error: scan.dns.resolvers is empty")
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
