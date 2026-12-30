// SPDX-License-Identifier: GPL-3.0-or-later

// Package ingestserver implements a handler for the ingest RPCs.
package ingestserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// ErrNoSuchPipeline indicates that no pipeline exists for the requested
// data type and pipeline name.
var ErrNoSuchPipeline = errors.New("ingestserver: no such pipeline")

// Pipeline models a pipeline for ingesting a data type.
type Pipeline interface {
	// Ingest ingests the given spanID and returns the result.
	//
	// This method must be concurrency safe.
	Ingest(spanID string) error
}

// pipelineKey is the key of the [Handler] pipelines map.
type pipelineKey struct {
	dataType string
	pipeline string
}

// Handler routes the ingest requests to the [Pipeline] registered
// for the requested data type and pipeline name.
type Handler struct {
	ingests *prometheus.CounterVec
	pm      map[pipelineKey]Pipeline
}

// NewHandler constructs a [*Handler] associated with no [Pipeline]
// and whose metrics are registered into reg.
func NewHandler(reg prometheus.Registerer) *Handler {
	return &Handler{
		ingests: promauto.With(reg).NewCounterVec(prometheus.CounterOpts{
			Name: "sonda_ingests_total",
			Help: "Number of spans that each pipeline ingested.",
		}, []string{"data_type", "pipeline", "result"}),
		pm: map[pipelineKey]Pipeline{},
	}
}

// AddPipeline registers p as the pipeline named pipeline for dataType.
//
// The [Pipeline] opens the spans of dataType on its own: the [Handler]
// uses dataType only to route the requests.
func (h *Handler) AddPipeline(dataType, pipeline string, p Pipeline) {
	h.pm[pipelineKey{dataType: dataType, pipeline: pipeline}] = p

	// Create the series now. Otherwise, increase() misses the first span,
	// because it does not see the change from zero.
	h.ingests.WithLabelValues(dataType, pipeline, "error")
	h.ingests.WithLabelValues(dataType, pipeline, "ok")
}

var _ ingestrpc.Handler = &Handler{}

// Handle implements [ingestrpc.Handler].
//
// This method is concurrency safe.
func (h *Handler) Handle(ctx context.Context, req *ingestrpc.Request) error {
	p, ok := h.pm[pipelineKey{dataType: req.DataType, pipeline: req.Pipeline}]
	if !ok {
		return fmt.Errorf("%w: dataType %q, pipeline %q", ErrNoSuchPipeline, req.DataType, req.Pipeline)
	}
	err := p.Ingest(req.SpanID)
	result := "ok"
	if err != nil {
		result = "error"
	}
	h.ingests.WithLabelValues(req.DataType, req.Pipeline, result).Inc()
	return err
}
