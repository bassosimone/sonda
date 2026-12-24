// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnopprom updates Prometheus metrics from the ptnop events of the spool spans.
package ptnopprom

import (
	"log/slog"

	"github.com/bassosimone/sonda/internal/spool"
	"github.com/bassosimone/sonda/internal/spoolfs"
	"github.com/bassosimone/sonda/internal/testable"
	"github.com/prometheus/client_golang/prometheus"
)

// Pipeline is the ETL pipeline updating Prometheus metrics from ptnop events.
//
// Construct using [NewPipeline].
type Pipeline struct {
	logger   *slog.Logger
	metrics  *metricsSet
	spoolDir spool.RootDir
}

// NewPipeline creates a [*Pipeline] reading spans from the spoolDir spool root
// (e.g., `/var/spool/sonda`) and whose metrics are registered into reg.
//
// Returns an error if [spoolfs.NewRootDir] fails. In such a case, it does not
// register any metric into reg.
func NewPipeline(env *testable.Environ, logger *slog.Logger,
	reg prometheus.Registerer, spoolDir string) (*Pipeline, error) {
	spoolRootDir, err := spoolfs.NewRootDir(env, spoolDir)
	if err != nil {
		return nil, err
	}
	pipeline := &Pipeline{
		logger:   logger,
		metrics:  newMetricsSet(reg),
		spoolDir: spoolRootDir,
	}
	return pipeline, nil
}
