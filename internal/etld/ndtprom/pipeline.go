// SPDX-License-Identifier: GPL-3.0-or-later

// Package ndtprom updates Prometheus metrics from the results of the ndt spans.
package ndtprom

import (
	"log/slog"

	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/scand/spool"
	"github.com/prometheus/client_golang/prometheus"
)

// Pipeline is the ETL pipeline updating Prometheus metrics from ndt results.
//
// Construct using [NewPipeline].
type Pipeline struct {
	logger   *slog.Logger
	metrics  *metricsSet
	spoolDir *spool.RootDir
}

// NewPipeline creates a [*Pipeline] reading spans from the spoolDir spool root
// (e.g., `/var/spool/sonda`) and whose metrics are registered into reg.
//
// Returns an error if [spool.NewRootDir] fails. In such a case, it does not
// register any metric into reg.
func NewPipeline(env *testable.Environ, logger *slog.Logger,
	reg prometheus.Registerer, spoolDir string) (*Pipeline, error) {
	spoolRootDir, err := spool.NewRootDir(env, spoolDir)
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
