// SPDX-License-Identifier: GPL-3.0-or-later

// Package ptnopprom updates Prometheus metrics from the ptnop events of the spool spans.
package ptnopprom

import (
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
)

// Pipeline is the ETL pipeline updating Prometheus metrics from ptnop events.
//
// Construct using [NewPipeline].
type Pipeline struct {
	logger  *slog.Logger
	metrics *metricsSet
}

// NewPipeline creates a [*Pipeline] whose metrics are registered into reg.
func NewPipeline(reg prometheus.Registerer, logger *slog.Logger) *Pipeline {
	return &Pipeline{logger: logger, metrics: newMetricsSet(reg)}
}
