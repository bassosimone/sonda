// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// Locate hostnames per deployment environment.
const (
	LocateHostnameProduction = "locate.measurementlab.net"
	LocateHostnameSandbox    = "locate-dot-mlab-sandbox.appspot.com"
	LocateHostnameStaging    = "locate-dot-mlab-staging.appspot.com"
)

// LocateRequest is a request for the locate service.
//
// The zero value is ready to use.
type LocateRequest struct {
	// Country restricts the query to servers in the given country.
	//
	// For example, "IT".
	Country string

	// MachineType restricts the query to a given machine type.
	//
	// Valid values: "physical", "virtual".
	MachineType string

	// Org restricts the query to servers managed by the given organization.
	//
	// For example, "mlab".
	Org string

	// ServiceName allows overriding the service name to query for.
	//
	// Default if unset: "ndt".
	//
	// Must be empty or match [LocateServiceNameTypePattern].
	ServiceName string

	// ServiceType allows overriding the service type to query for.
	//
	// Default if unset: "ndt7".
	//
	// Must be empty or match [LocateServiceNameTypePattern].
	ServiceType string

	// Sites restricts the query to the specified sites.
	//
	// For example, "mil05".
	Sites []string

	// Strict causes the query to fail if there are no servers in
	// the given Country. Has no effect if Country is not set.
	Strict bool
}

// LocateResponse is the response from the locate service.
type LocateResponse struct {
	Results []LocateResponseResult `json:"results"`
}

// LocateResponseResult is one of the [LocateResponse.Results] field type.
type LocateResponseResult struct {
	Machine  string                 `json:"machine"`
	Hostname string                 `json:"hostname"`
	Location LocateResponseLocation `json:"location"`
	URLs     map[string]string      `json:"urls"`
}

// LocateResponseLocation is the [LocateResponseResult.Location] field type.
type LocateResponseLocation struct {
	City    string `json:"city"`
	Country string `json:"country"`
}

// LocateHTTPClient abstracts over [*http.Client].
type LocateHTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// LocateClient is a client for the locate service.
//
// The zero value is ready to use.
type LocateClient struct {
	// HTTPClient allows overriding the [LocateHTTPClient] to use.
	//
	// Default if unset: [net/http.DefaultClient].
	HTTPClient LocateHTTPClient

	// Hostname allows overriding the locate hostname to use.
	//
	// Default if unset: [LocateHostnameProduction].
	Hostname string

	// UserAgent is the user-agent header to use.
	//
	// If unset, we use the Go default.
	UserAgent string
}

// LocateServiceNameTypePattern is the pattern to validate ServiceName and ServiceType.
const LocateServiceNameTypePattern = `^[a-z][a-z0-9]*$`

var locateServiceNameTypeRegexp = regexp.MustCompile(LocateServiceNameTypePattern)

// LocateTracer traces the locate events.
//
// After OnLocateHTTPRequest, [*LocateClient.Nearest] calls either
// OnLocateNearestResponse on success or OnLocateErr on failure.
type LocateTracer interface {
	OnLocateHTTPRequest(req *http.Request)
	OnLocateHTTPResponse(resp *http.Response)
	OnLocateNearestResponse(resp *LocateResponse)
	OnLocateErr(err error)
}

// Nearest sends [*LocateRequest] to the `/v2/nearest` API endpoint.
func (c *LocateClient) Nearest(
	ctx context.Context, req *LocateRequest, tracer LocateTracer) (*LocateResponse, error) {
	// Validate the service name and pattern overrides.
	if req.ServiceName != "" && !locateServiceNameTypeRegexp.MatchString(req.ServiceName) {
		return nil, fmt.Errorf(
			"ServiceName: expected %q, got %q", LocateServiceNameTypePattern, req.ServiceName)
	}
	if req.ServiceType != "" && !locateServiceNameTypeRegexp.MatchString(req.ServiceType) {
		return nil, fmt.Errorf(
			"ServiceType: expected %q, got %q", LocateServiceNameTypePattern, req.ServiceType)
	}

	// Select client and hostname honoring overrides.
	var (
		client      = c.HTTPClient
		hostname    = c.Hostname
		serviceName = req.ServiceName
		serviceType = req.ServiceType
	)
	if client == nil {
		client = http.DefaultClient
	}
	if hostname == "" {
		hostname = LocateHostnameProduction
	}
	if serviceName == "" {
		serviceName = "ndt"
	}
	if serviceType == "" {
		serviceType = "ndt7"
	}

	// Create the HTTP request URL.
	query := &url.Values{}
	if req.Country != "" {
		query.Add("country", req.Country)
	}
	if req.MachineType != "" {
		query.Add("machine-type", req.MachineType)
	}
	if req.Org != "" {
		query.Add("org", req.Org)
	}
	for _, site := range req.Sites {
		query.Add("site", site)
	}
	if req.Strict {
		query.Add("strict", "true")
	}
	target := &url.URL{
		Scheme:   "https",
		Host:     hostname,
		Path:     fmt.Sprintf("/v2/nearest/%s/%s", serviceName, serviceType),
		RawQuery: query.Encode(),
	}

	// Create the HTTP request
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), http.NoBody)
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		httpReq.Header.Set("User-Agent", c.UserAgent)
	}
	tracer.OnLocateHTTPRequest(httpReq)

	// Perform 1+ HTTP round trips to get the response.
	httpResp, err := client.Do(httpReq)
	if err != nil {
		tracer.OnLocateErr(err)
		return nil, err
	}
	defer httpResp.Body.Close()
	tracer.OnLocateHTTPResponse(httpResp)
	if httpResp.StatusCode != http.StatusOK {
		err := fmt.Errorf("expected %d, got %d", http.StatusOK, httpResp.StatusCode)
		tracer.OnLocateErr(err)
		return nil, err
	}

	// Read the response body up to a reasonable upper bound.
	const maxResponseBodySize = 1 << 20
	rawBody, err := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBodySize))
	if err != nil {
		tracer.OnLocateErr(err)
		return nil, err
	}

	// Parse the response body.
	var resp LocateResponse
	if err := json.Unmarshal(rawBody, &resp); err != nil {
		tracer.OnLocateErr(err)
		return nil, err
	}
	tracer.OnLocateNearestResponse(&resp)
	return &resp, nil
}

// DownloadServerEndpoints returns the download [*ServerEndpoint] in a [*LocateResponse].
//
// The scheme MUST be "ws" or "wss". The returned list follows the order of
// the results and is independent of the list returned by
// [*LocateResponse.UploadServerEndpoints].
func (r *LocateResponse) DownloadServerEndpoints(scheme, userAgent string) ([]*ServerEndpoint, error) {
	return r.serverEndpoints(scheme+":///ndt/v7/download", userAgent)
}

// UploadServerEndpoints returns the upload [*ServerEndpoint] in a [*LocateResponse].
//
// The scheme MUST be "ws" or "wss". The returned list follows the order of
// the results and is independent of the list returned by
// [*LocateResponse.DownloadServerEndpoints].
func (r *LocateResponse) UploadServerEndpoints(scheme, userAgent string) ([]*ServerEndpoint, error) {
	return r.serverEndpoints(scheme+":///ndt/v7/upload", userAgent)
}

func (r *LocateResponse) serverEndpoints(filter, userAgent string) ([]*ServerEndpoint, error) {
	out := make([]*ServerEndpoint, 0, len(r.Results))
	for _, entry := range r.Results {
		rawTarget, ok := entry.URLs[filter]
		if !ok {
			continue
		}
		target, err := url.Parse(rawTarget)
		if err != nil {
			return nil, fmt.Errorf("serverEndpoints: %w", err)
		}
		query, err := url.ParseQuery(target.RawQuery)
		if err != nil {
			return nil, fmt.Errorf("serverEndpoints: %w", err)
		}
		var port uint16 // zero means: deduce from scheme
		if portStr := target.Port(); portStr != "" {
			value, err := strconv.ParseUint(portStr, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("serverEndpoints: %w", err)
			}
			port = uint16(value)
		}
		out = append(out, &ServerEndpoint{
			Host:      target.Hostname(),
			Path:      target.Path,
			Port:      port,
			Query:     query,
			Scheme:    target.Scheme,
			UserAgent: userAgent,
		})
	}
	if len(out) <= 0 {
		return nil, fmt.Errorf("serverEndpoints: no servers for filter %q", filter)
	}
	return out, nil
}
