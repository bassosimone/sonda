// SPDX-License-Identifier: GPL-3.0-or-later

package ptnoparchive

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
)

// expireOldDays removes the daily files, compressed or not, whose day
// ended before or at cutoff.
//
// The cutoff is now minus the configured maxDays. When maxDays is zero,
// this method does nothing and returns nil.
//
// Returns the joined errors of the files we could not remove.
func (p *Pipeline) expireOldDays() error {
	if p.maxDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -p.maxDays)
	dentries, err := p.env.ReadDir(p.dir)
	if err != nil {
		p.logger.Warn("env.ReadDir", slog.Any("err", err))
		return err
	}

	var errv []error
	for _, dentry := range dentries {
		// 1. only consider the daily files.
		name := dentry.Name()
		base := strings.TrimSuffix(name, ".zst")
		if !dentry.Type().IsRegular() || !strings.HasSuffix(base, compressDailySuffix) {
			continue
		}
		day, err := time.Parse("20060102", strings.TrimSuffix(base, compressDailySuffix))
		if err != nil {
			p.logger.Warn("time.Parse", slog.Any("err", err), slog.String("name", name))
			continue
		}

		// 2. skip the days that are still within the retention period.
		if day.AddDate(0, 0, 1).After(cutoff) {
			continue
		}

		// 3. remove the file.
		path := filepath.Join(p.dir, name)
		if err := p.env.Remove(path); err != nil {
			p.logger.Warn("env.Remove", slog.Any("err", err), slog.String("path", path))
			errv = append(errv, err)
			continue
		}
		p.logger.Info("expireOldDays", slog.String("path", path))
	}
	return errors.Join(errv...)
}
