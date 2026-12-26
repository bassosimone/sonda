// SPDX-License-Identifier: GPL-3.0-or-later

// Package ndtserver implements the ndt RPC server.
package ndtserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/bassosimone/llws"
	"github.com/bassosimone/sonda/internal/common/buildcfg"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/measured/ndtrpc"
	"github.com/bassosimone/sonda/internal/ndt/ndtarchival"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
)

// Handler handles RPC requests.
//
// Construct using the [NewHandler] constructor.
type Handler struct {
	env *testable.Environ
}

// NewHandler constructs a new [*Handler].
func NewHandler(env *testable.Environ) *Handler {
	return &Handler{env}
}

var _ ndtrpc.Handler = &Handler{}

// Handle implements [ndtrpc.Handler].
//
// We run the download and then the upload subtest, using the first server
// returned by locate, unless the request sets the server address.
func (h *Handler) Handle(ctx context.Context, req *ndtrpc.Request,
	events io.Writer) (*ndtarchival.Result, *ndtarchival.Result, error) {
	// 1. Validate the inputs.
	if err := ndtrpc.ValidateSpanID(req.SpanID); err != nil {
		return nil, nil, fmt.Errorf("%s%s", ndtrpc.UsageErrorPrefix, err.Error())
	}
	scheme := req.Scheme
	switch scheme {
	case "":
		scheme = "wss"
	case "ws", "wss":
		// nothing
	default:
		return nil, nil, fmt.Errorf("%sinvalid scheme %q", ndtrpc.UsageErrorPrefix, scheme)
	}
	userAgent := req.UserAgent
	if userAgent == "" {
		userAgent = "sonda/" + buildcfg.Version
	}

	// 2. Create the structured logger writing the measurement events.
	logger := newServeLogger(events, req.SpanID)

	// 3. Write incoming request.
	logger.Info("sondaNdtRunContext", slog.Any("request", req), slog.Time("t", time.Now()))

	// 4. Obtain the download and upload endpoints.
	epnt := &ndtguts.ServerEndpoint{
		Host:               req.Address,
		HostHeaderOverride: req.HostHeaderOverride,
		Port:               req.Port,
		SNIOverride:        req.SNIOverride,
		Scheme:             scheme,
		SkipVerify:         req.SkipVerify,
		UserAgent:          userAgent,
	}
	httpClient := newHTTPClient(h.env.Dialer)
	defer httpClient.CloseIdleConnections()
	locateClient := &ndtguts.LocateClient{
		HTTPClient: httpClient,
		Hostname:   req.LocateHostname,
		UserAgent:  userAgent,
	}
	locateRequest := &ndtguts.LocateRequest{
		Country:     req.LocateCountry,
		MachineType: req.LocateMachineType,
		Org:         req.LocateOrg,
		Sites:       req.LocateSites,
		Strict:      req.LocateStrict,
	}
	downloads, uploads, err := maybeLocateNearest(
		ctx, locateClient, epnt, locateRequest, newLocateTracer(logger))
	if err != nil {
		return nil, nil, err
	}

	// 5. Run the subtests.
	download, downloadErr := subtestDownload(ctx, h.env.Dialer, downloads, req.CCA, logger)
	upload, uploadErr := subtestUpload(ctx, h.env.Dialer, uploads, req.CCA, logger)
	return download, upload, errors.Join(downloadErr, uploadErr)
}

// maybeLocateNearest returns the download and upload endpoints to use.
func maybeLocateNearest(
	ctx context.Context,
	client *ndtguts.LocateClient,
	epnt *ndtguts.ServerEndpoint,
	req *ndtguts.LocateRequest,
	tracer ndtguts.LocateTracer,
) ([]*ndtguts.ServerEndpoint, []*ndtguts.ServerEndpoint, error) {
	// 1. If the user has selected a server, just use it.
	if epnt.Host != "" {
		download, upload := epnt.Clone(), epnt.Clone()
		download.Path, upload.Path = ndtguts.DownloadPath, ndtguts.UploadPath
		return []*ndtguts.ServerEndpoint{download}, []*ndtguts.ServerEndpoint{upload}, nil
	}

	// 2. Otherwise, query locate.
	resp, err := client.Nearest(ctx, req, tracer)
	if err != nil {
		return nil, nil, fmt.Errorf("locate: %w", err)
	}

	// 3. Transform the locate response into server endpoints.
	downloads, err := resp.DownloadServerEndpoints(epnt.Scheme, client.UserAgent)
	if err != nil {
		return nil, nil, fmt.Errorf("locate: %w", err)
	}
	uploads, err := resp.UploadServerEndpoints(epnt.Scheme, client.UserAgent)
	if err != nil {
		return nil, nil, fmt.Errorf("locate: %w", err)
	}
	return downloads, uploads, nil
}

// newHTTPClient returns an [*http.Client] like [http.DefaultClient]
// except that it uses the given dialer.
func newHTTPClient(dialer testable.Dialer) *http.Client {
	txp := http.DefaultTransport.(*http.Transport).Clone()
	txp.DialContext = dialer.DialContext
	return &http.Client{Transport: txp}
}

// dialFirst dials the endpoints in order and returns the first connection
// that succeeds. On failure, it returns all the dial errors. It stops early
// when the context is done. We only retry the dial: once a subtest has
// started, its failure is a measurement result.
func dialFirst(ctx context.Context, dialer ndtguts.Dialer, epnts []*ndtguts.ServerEndpoint,
	cca string, logger *slog.Logger, subtest string) (*llws.Conn, *ndtguts.SamplingConn, error) {
	errv := []error{}
	for _, epnt := range epnts {
		conn, samplingConn, err := ndtguts.Dial(ctx, dialer, epnt, cca, newDialTracer(logger, subtest))
		if err == nil {
			return conn, samplingConn, nil
		}
		errv = append(errv, fmt.Errorf("%s: %w", epnt.Host, err))
		if ctx.Err() != nil {
			break
		}
	}
	if len(errv) <= 0 {
		errv = append(errv, errors.New("no server endpoints"))
	}
	return nil, nil, errors.Join(errv...)
}

// subtestDownload runs the download subtest and returns its result, which
// is nil when we could not connect, and the error that occurred, if any.
//
// We try the endpoints in order until a dial succeeds. See [dialFirst].
func subtestDownload(ctx context.Context, dialer ndtguts.Dialer, epnts []*ndtguts.ServerEndpoint,
	cca string, logger *slog.Logger) (*ndtarchival.Result, error) {
	conn, samplingConn, err := dialFirst(ctx, dialer, epnts, cca, logger, "download")
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	gen := ndtguts.NullMLabUUIDGenerator{}
	result := ndtarchival.NewResult(samplingConn)
	result.StartTime = time.Now().UTC()
	tracer := newSubtestTracer(logger, "download")
	err = ndtguts.ReceiverSubtest(ctx, conn, 0, gen, samplingConn, tracer) // takes conn ownership
	result.EndTime = time.Now().UTC()
	result.Download = tracer.subtest(func(sample *ndtguts.ConnIOSample) int64 {
		return sample.TotRecv
	})
	if err != nil {
		return result, fmt.Errorf("download: %w", err)
	}
	return result, nil
}

// subtestUpload is like [subtestDownload] but for the upload subtest.
func subtestUpload(ctx context.Context, dialer ndtguts.Dialer, epnts []*ndtguts.ServerEndpoint,
	cca string, logger *slog.Logger) (*ndtarchival.Result, error) {
	conn, samplingConn, err := dialFirst(ctx, dialer, epnts, cca, logger, "upload")
	if err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	gen := ndtguts.NullMLabUUIDGenerator{}
	result := ndtarchival.NewResult(samplingConn)
	result.StartTime = time.Now().UTC()
	tracer := newSubtestTracer(logger, "upload")
	err = ndtguts.SenderSubtest(ctx, conn, 0, gen, samplingConn, tracer) // takes conn ownership
	result.EndTime = time.Now().UTC()
	result.Upload = tracer.subtest(func(sample *ndtguts.ConnIOSample) int64 {
		return sample.TotSent
	})
	if err != nil {
		return result, fmt.Errorf("upload: %w", err)
	}
	return result, nil
}

// newServeLogger creates the JSON logger writing to w and bound to the span ID.
//
// We omit the top-level time field: each event carries its own "t".
func newServeLogger(w io.Writer, spanID string) *slog.Logger {
	logger := slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: slog.LevelDebug,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey && len(groups) <= 0 {
				return slog.Attr{}
			}
			return attr
		},
	}))
	if len(spanID) > 0 {
		logger = logger.With("spanId", spanID)
	}
	return logger
}
