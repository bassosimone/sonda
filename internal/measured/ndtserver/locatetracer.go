// SPDX-License-Identifier: GPL-3.0-or-later

package ndtserver

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
)

// locateTracer implements [ndtguts.LocateTracer].
//
// We emit locateStart, then locateHttpResponse if we receive a response,
// and always locateDone, which carries the start time as "t0" and "err",
// which is null on success. We fold OnLocateErr into locateDone.
//
// No mutex because [*ndtguts.LocateClient.Nearest] calls the methods sequentially.
//
// Use [newLocateTracer] to construct.
type locateTracer struct {
	logger *slog.Logger

	// t0 is when the locate request started.
	t0 time.Time
}

var _ ndtguts.LocateTracer = &locateTracer{}

// newLocateTracer creates a [*locateTracer].
func newLocateTracer(logger *slog.Logger) *locateTracer {
	return &locateTracer{logger: logger}
}

// OnLocateHTTPRequest implements [ndtguts.LocateTracer].
func (t *locateTracer) OnLocateHTTPRequest(req *http.Request) {
	t.t0 = time.Now()
	t.logger.Info("locateStart",
		slog.String("method", req.Method),
		slog.Time("t", t.t0),
		slog.String("url", req.URL.String()),
		slog.String("userAgent", req.Header.Get("User-Agent")))
}

// OnLocateHTTPResponse implements [ndtguts.LocateTracer].
func (t *locateTracer) OnLocateHTTPResponse(resp *http.Response) {
	t.logger.Info("locateHttpResponse",
		slog.Int64("status", int64(resp.StatusCode)),
		slog.Time("t", time.Now()))
}

// OnLocateNearestResponse implements [ndtguts.LocateTracer].
func (t *locateTracer) OnLocateNearestResponse(resp *ndtguts.LocateResponse) {
	t.logger.Info("locateDone",
		slog.Any("err", nil),
		slog.Int64("numServers", int64(len(resp.Results))),
		slog.Time("t", time.Now()),
		slog.Time("t0", t.t0))
}

// OnLocateErr implements [ndtguts.LocateTracer].
func (t *locateTracer) OnLocateErr(err error) {
	t.logger.Warn("locateDone",
		slog.Any("err", err),
		slog.Time("t", time.Now()),
		slog.Time("t0", t.t0))
}
