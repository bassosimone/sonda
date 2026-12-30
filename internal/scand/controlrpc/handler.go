// SPDX-License-Identifier: GPL-3.0-or-later

// Package controlrpc contains the control RPCs of `sonda-scand`.
package controlrpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/localhttp"
	"github.com/bassosimone/sonda/internal/scand/jobcontrol"
)

// SocketName is the control socket name inside the `sonda-scand` runtime
// directory (e.g., `/run/sonda/scand/control.sock`).
const SocketName = "control.sock"

const (
	maxRequestBodySize = 1 << 20
	pathCancel         = "/api/cancel"
	pathDisable        = "/api/disable"
	pathEnable         = "/api/enable"
	pathJobs           = "/api/jobs"
	pathTrigger        = "/api/trigger"
	pathWorkflows      = "/api/workflows"
)

type workflowRequest struct {
	Workflow string `json:"workflow"`
}

type cancelRequest struct {
	JobID jobcontrol.JobID `json:"jobId"`
}

type simpleResponse struct {
	Error string `json:"error"`

	// Only set by a successful trigger.
	JobID    jobcontrol.JobID `json:"jobId,omitempty"`
	JobState jobcontrol.State `json:"jobState,omitempty"`
}

type jobsResponse struct {
	Error string     `json:"error"`
	Jobs  []jobEntry `json:"jobs"`
}

type jobEntry struct {
	JobID    jobcontrol.JobID `json:"jobId"`
	JobState jobcontrol.State `json:"jobState"`
	Workflow string           `json:"workflow"`

	// Missing when they are zero: see [jobcontrol.Info].
	StartTime time.Time         `json:"startTime,omitzero"`
	EndTime   time.Time         `json:"endTime,omitzero"`
	JobResult jobcontrol.Result `json:"jobResult,omitempty"`
}

type workflowsResponse struct {
	Error     string         `json:"error"`
	Workflows []WorkflowInfo `json:"workflows"`
}

// WorkflowInfo contains information about a workflow.
type WorkflowInfo struct {
	Enabled bool `json:"enabled"`

	// LastRun is zero when the workflow never ran.
	LastRun time.Time `json:"lastRun,omitzero"`

	// NextRun is zero when the workflow never ran. It has no
	// effect when the workflow is disabled.
	NextRun time.Time `json:"nextRun,omitzero"`

	Workflow string `json:"workflow"`
}

// ErrNotFound is the error that a [Handler] wraps to cause a 404 status.
var ErrNotFound = errors.New("controlrpc: not found")

// JobInfo contains information about a triggered job.
type JobInfo struct {
	JobID jobcontrol.JobID
	State jobcontrol.State
}

// Handler handles the control RPCs.
//
// All returned errors cause a 500 status except [ErrNotFound].
type Handler interface {
	// Cancel cancels a pending or running job.
	Cancel(ctx context.Context, jobID jobcontrol.JobID) error

	// Disable disables a workflow.
	Disable(ctx context.Context, workflow string) error

	// Enable enables a workflow.
	Enable(ctx context.Context, workflow string) error

	// Jobs returns the pending and running jobs, sorted by workflow, and
	// then the last terminated jobs, the last terminated first.
	Jobs(ctx context.Context) ([]jobcontrol.Info, error)

	// Trigger asks to run a workflow as soon as possible, and
	// returns the ID and the state of its job.
	Trigger(ctx context.Context, workflow string) (JobInfo, error)

	// Workflows returns the workflows, sorted by name.
	Workflows(ctx context.Context) ([]WorkflowInfo, error)
}

// HTTPHandler is an [http.Handler] routing HTTP calls to [Handler].
//
// Use [NewHTTPHandler] to construct.
type HTTPHandler struct {
	h Handler
}

// NewHTTPHandler creates and returns a new [*HTTPHandler].
func NewHTTPHandler(handler Handler) *HTTPHandler {
	return &HTTPHandler{handler}
}

// Register registers the [*HTTPHandler] routes with the given [*http.ServeMux].
func (h *HTTPHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST "+pathCancel, h.cancel)
	mux.HandleFunc("POST "+pathEnable, h.enable)
	mux.HandleFunc("POST "+pathDisable, h.disable)
	mux.HandleFunc("GET "+pathJobs, h.jobs)
	mux.HandleFunc("POST "+pathTrigger, h.trigger)
	mux.HandleFunc("GET "+pathWorkflows, h.workflows)
}

func (h *HTTPHandler) cancel(rw http.ResponseWriter, httpReq *http.Request) {
	var req cancelRequest
	ctx, logger := h.contextAndSlogLogger(httpReq)
	if err := h.decodeRequestBody(rw, httpReq, &req); err != nil {
		h.simpleResponse("cancel", err.Error(), logger, rw, http.StatusBadRequest)
		return
	}
	logger = logger.With(slog.String("jobId", string(req.JobID)))
	err := h.h.Cancel(ctx, req.JobID)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	h.simpleResponse("cancel", errorMessage, logger, rw, statusCode)
}

func (h *HTTPHandler) enable(rw http.ResponseWriter, httpReq *http.Request) {
	var req workflowRequest
	ctx, logger := h.contextAndSlogLogger(httpReq)
	if err := h.decodeRequestBody(rw, httpReq, &req); err != nil {
		h.simpleResponse("enable", err.Error(), logger, rw, http.StatusBadRequest)
		return
	}
	logger = logger.With(slog.String("workflow", req.Workflow))
	err := h.h.Enable(ctx, req.Workflow)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	h.simpleResponse("enable", errorMessage, logger, rw, statusCode)
}

func (h *HTTPHandler) disable(rw http.ResponseWriter, httpReq *http.Request) {
	var req workflowRequest
	ctx, logger := h.contextAndSlogLogger(httpReq)
	if err := h.decodeRequestBody(rw, httpReq, &req); err != nil {
		h.simpleResponse("disable", err.Error(), logger, rw, http.StatusBadRequest)
		return
	}
	logger = logger.With(slog.String("workflow", req.Workflow))
	err := h.h.Disable(ctx, req.Workflow)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	h.simpleResponse("disable", errorMessage, logger, rw, statusCode)
}

func (h *HTTPHandler) jobs(rw http.ResponseWriter, httpReq *http.Request) {
	ctx, logger := h.contextAndSlogLogger(httpReq)
	infos, err := h.h.Jobs(ctx)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	resp := jobsResponse{Error: errorMessage, Jobs: make([]jobEntry, 0, len(infos))}
	for _, info := range infos {
		resp.Jobs = append(resp.Jobs, jobEntry{
			JobID:     info.ID,
			JobState:  info.State,
			Workflow:  info.Workflow,
			StartTime: info.StartTime,
			EndTime:   info.EndTime,
			JobResult: info.Result,
		})
	}
	// Use Debug because a client may poll.
	logger.Debug("jobs", slog.Int("statusCode", statusCode), slog.String("err", errorMessage))
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(statusCode)
	rw.Write(runtimex.PanicOnError1(json.Marshal(resp)))
}

func (h *HTTPHandler) trigger(rw http.ResponseWriter, httpReq *http.Request) {
	var req workflowRequest
	ctx, logger := h.contextAndSlogLogger(httpReq)
	if err := h.decodeRequestBody(rw, httpReq, &req); err != nil {
		h.simpleResponse("trigger", err.Error(), logger, rw, http.StatusBadRequest)
		return
	}
	logger = logger.With(slog.String("workflow", req.Workflow))
	info, err := h.h.Trigger(ctx, req.Workflow)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	resp := simpleResponse{Error: errorMessage, JobID: info.JobID, JobState: info.State}
	h.writeResponse("trigger", resp, logger, rw, statusCode)
}

func (h *HTTPHandler) workflows(rw http.ResponseWriter, httpReq *http.Request) {
	ctx, logger := h.contextAndSlogLogger(httpReq)
	infos, err := h.h.Workflows(ctx)
	errorMessage, statusCode := h.errorMessageAndStatusCode(err)
	resp := workflowsResponse{Error: errorMessage, Workflows: append([]WorkflowInfo{}, infos...)}
	// Use Debug because a client may poll.
	logger.Debug("workflows", slog.Int("statusCode", statusCode), slog.String("err", errorMessage))
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(statusCode)
	rw.Write(runtimex.PanicOnError1(json.Marshal(resp)))
}

func (h *HTTPHandler) decodeRequestBody(rw http.ResponseWriter, req *http.Request, vp any) error {
	body := http.MaxBytesReader(rw, req.Body, maxRequestBodySize)
	return json.NewDecoder(body).Decode(vp)
}

func (h *HTTPHandler) contextAndSlogLogger(req *http.Request) (context.Context, *slog.Logger) {
	ctx := req.Context()
	logger := localhttp.ConnLogger(ctx)
	return ctx, logger
}

func (h *HTTPHandler) errorMessageAndStatusCode(err error) (string, int) {
	var (
		errorMessage = ""
		statusCode   = http.StatusOK
	)
	switch {
	case errors.Is(err, ErrNotFound):
		errorMessage = err.Error()
		statusCode = http.StatusNotFound
	case err != nil:
		errorMessage = err.Error()
		statusCode = http.StatusInternalServerError
	default:
		// nothing
	}
	return errorMessage, statusCode
}

func (h *HTTPHandler) simpleResponse(
	apiName, errorMessage string,
	logger *slog.Logger,
	rw http.ResponseWriter,
	statusCode int,
) {
	h.writeResponse(apiName, simpleResponse{Error: errorMessage, JobID: "", JobState: ""}, logger, rw, statusCode)
}

func (h *HTTPHandler) writeResponse(
	apiName string,
	resp simpleResponse,
	logger *slog.Logger,
	rw http.ResponseWriter,
	statusCode int,
) {
	rw.Header().Set("Content-Type", "application/json")
	logger = logger.With(slog.Int("statusCode", statusCode))
	rw.WriteHeader(statusCode)
	h.logCallResult(logger, apiName, resp.Error)
	rw.Write(runtimex.PanicOnError1(json.Marshal(resp)))
}

func (h *HTTPHandler) logCallResult(logger *slog.Logger, apiName, errorMessage string) {
	switch errorMessage {
	case "":
		logger.Info(apiName, slog.String("err", errorMessage))
	default:
		logger.Warn(apiName, slog.String("err", errorMessage))
	}
}
