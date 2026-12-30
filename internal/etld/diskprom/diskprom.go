// SPDX-License-Identifier: GPL-3.0-or-later

// Package diskprom exports the disk space used by the spool and the
// archive as Prometheus metrics.
package diskprom

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// updateInterval is the interval between two updates.
//
// On 2026-12-30, visiting 1000 spans (about 6 hours of the default workflows)
// on tmpfs took 30 ms of CPU time, so the cost is about 0.01% of a core.
const updateInterval = 5 * time.Minute

// Updater updates the disk usage metrics.
//
// Construct using [NewUpdater].
type Updater struct {
	dirs   map[string]string
	env    *testable.Environ
	logger *slog.Logger
	usage  *prometheus.GaugeVec
}

// NewUpdater returns an [*Updater] for the data type directories inside spoolDir and
// archiveDir (e.g., `/var/spool/sonda`), whose metrics are registered into reg.
func NewUpdater(env *testable.Environ, logger *slog.Logger,
	reg prometheus.Registerer, spoolDir, archiveDir string) *Updater {
	return &Updater{
		dirs: map[string]string{
			"archive/ndt":   filepath.Join(archiveDir, "ndt"),
			"archive/ptnop": filepath.Join(archiveDir, "ptnop"),
			"spool/ndt":     filepath.Join(spoolDir, "ndt"),
			"spool/ptnop":   filepath.Join(spoolDir, "ptnop"),
		},
		env:    env,
		logger: logger,
		usage: promauto.With(reg).NewGaugeVec(prometheus.GaugeOpts{
			Name: "sonda_disk_usage_bytes",
			Help: "Disk space used by each directory, updated every few minutes.",
		}, []string{"dir"}),
	}
}

// Loop updates the metrics at startup and then every [updateInterval],
// until the context is done.
func (u *Updater) Loop(ctx context.Context) {
	ticker := time.NewTicker(updateInterval)
	defer ticker.Stop()
	for {
		u.update()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// update visits each directory and updates its metric. When a visit
// fails, we log and keep the previous value.
func (u *Updater) update() {
	for name, dir := range u.dirs {
		total, err := u.visit(dir)
		if err != nil {
			u.logger.Warn("disk usage", slog.String("dir", dir), slog.Any("err", err))
			continue
		}
		u.usage.WithLabelValues(name).Set(float64(total))
	}
}

// visit returns the disk space used by the content of dir.
//
// We ignore what does not exist: scand removes old spans while we
// visit, and creates the data type directories when it needs them.
func (u *Updater) visit(dir string) (int64, error) {
	entries, err := u.env.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	var total int64
	for _, entry := range entries {
		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		total += diskSize(info)

		if entry.IsDir() {
			count, err := u.visit(filepath.Join(dir, entry.Name()))
			if err != nil {
				return 0, err
			}
			total += count
		}
	}
	return total, nil
}
