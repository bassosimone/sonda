// SPDX-License-Identifier: GPL-3.0-or-later

// Package ingestserver implements a handler for the ingest RPCs.
package ingestserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/bassosimone/sonda/internal/etld/ingestrpc"
)

// ErrNoSuchPipeline indicates that the requested pipeline does not exist.
var ErrNoSuchPipeline = errors.New("ingestserver: no such pipeline")

// Pipeline models a pipeline for ingesting a data type.
type Pipeline interface {
	// Ingest ingests the given spanID and returns the result.
	//
	// This method must be concurrency safe.
	Ingest(spanID string) (int64, error)
}

// Handler handles requests for ingesting a data type.
type Handler struct {
	pm map[string]Pipeline
}

// NewHandler constructs a [*Handler] associated with no [Pipeline].
func NewHandler() *Handler {
	return &Handler{
		pm: map[string]Pipeline{},
	}
}

// AddPipeline binds a [Pipeline] to a handler using the [Pipeline] name.
func (h *Handler) AddPipeline(name string, p Pipeline) {
	h.pm[name] = p
}

var _ ingestrpc.Handler = &Handler{}

// Handle implements [ingestrpc.Handler].
//
// This method is concurrency safe.
func (h *Handler) Handle(ctx context.Context, req *ingestrpc.Request) error {
	p, ok := h.pm[req.Pipeline]
	if !ok {
		return fmt.Errorf("%w: %q", ErrNoSuchPipeline, req.Pipeline)
	}
	_, err := p.Ingest(req.SpanID)
	return err
}
