// SPDX-License-Identifier: GPL-3.0-or-later

package ptnopserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/bassosimone/dnscodec"
	"github.com/bassosimone/ptnop"
	"github.com/bassosimone/runtimex"
	"github.com/bassosimone/sonda/internal/common/testable"
	"github.com/bassosimone/sonda/internal/measured/ptnoprpc"
	"github.com/miekg/dns"
	"github.com/pion/stun/v3"
)

// pipelineSLogger is the [*slog.Logger] used by [runPipeline].
type pipelineSLogger interface {
	ptnop.SLogger
	Error(msg string, args ...any)
	Warn(msg string, args ...any)
}

// pipelineInput contains the validated inputs shared by all pipelines.
//
// Fields that are nil under some configurations are explicitly documented as such.
//
// Use the [newPipelineInput] function to construct.
type pipelineInput struct {
	// addrPort is the remote endpoint address to connect to.
	addrPort netip.AddrPort

	// bodyFp is where to write the HTTP response body (io.Discard unless
	// the request sets HTTPBodyFile for the http or https pipelines).
	bodyFp io.Writer

	// env is the testable environ.
	env *testable.Environ

	// httpBodyTimeoutIsOK tells HTTP pipelines to treat a timeout when
	// reading the response body exactly like a success.
	//
	// Useful when we download large bodies for speed testing.
	httpBodyTimeoutIsOK bool

	// httpReq is the HTTP request (nil except for http, https, dns-over-https).
	httpReq *http.Request

	// logger emits the structured logs (backfilled by server.go).
	logger pipelineSLogger

	// maxResponseBodySize is the maximum response body size.
	maxResponseBodySize int64

	// name is the pipeline name.
	name string

	// query is the DNS query (nil except for dns-over-*).
	query *dnscodec.Query

	// tlsConfig is the TLS config (nil except for https, tls, dns-over-https, dns-over-tls).
	tlsConfig *tls.Config
}

// newPipelineInput validates the request and returns the inputs that the selected
// pipeline needs. This function does not perform any I/O: in particular, it does not create
// files, such that [serveLine] can reject a request before touching the spool.
func newPipelineInput(ctx context.Context,
	env *testable.Environ, req *ptnoprpc.Request, body io.Writer) (*pipelineInput, error) {
	// 0. Initialize with defaults
	input := &pipelineInput{
		addrPort:            netip.AddrPort{},
		bodyFp:              io.Discard, // we are always able to "write"
		env:                 env,
		httpBodyTimeoutIsOK: req.HTTPResponseBodyTimeoutIsOK,
		httpReq:             nil,
		logger:              nil,
		maxResponseBodySize: req.HTTPMaxResponseBodySize,
		name:                req.Pipeline,
		query:               nil,
		tlsConfig:           nil,
	}

	// 1. Validate the pipeline name.
	switch req.Pipeline {
	case "dns-over-https", "dns-over-tcp", "dns-over-tls", "dns-over-udp",
		"http", "https", "stun", "tcp", "tls":
	default:
		return nil, errUnknownPipeline(req.Pipeline)
	}

	// 2. Validate the endpoint.
	addrPort, err := netip.ParseAddrPort(req.AddrPort)
	if err != nil {
		return nil, err
	}
	input.addrPort = addrPort

	// 3. Build the TLS config, if needed.
	switch req.Pipeline {
	case "dns-over-https", "dns-over-tls", "https", "tls":
		if req.SNI == "" {
			return nil, errors.New("the SNI must not be empty")
		}
		input.tlsConfig = &tls.Config{
			NextProtos: req.ALPN,
			ServerName: req.SNI,
		}
	}

	// 4. Build the HTTP request, if needed.
	switch req.Pipeline {
	case "dns-over-https", "http", "https":
		httpReq, err := newPipelineHTTPRequest(ctx, req)
		if err != nil {
			return nil, err
		}
		input.httpReq = httpReq
	}

	// 5. Build the DNS query, if needed.
	switch req.Pipeline {
	case "dns-over-https", "dns-over-tcp", "dns-over-tls", "dns-over-udp":
		qtype := dns.StringToType[req.DNSQueryType]
		if qtype == 0 {
			return nil, fmt.Errorf("invalid dns query type: %q", req.DNSQueryType)
		}
		query := dnscodec.NewQuery(req.DNSQueryName, qtype)
		if _, err := query.NewMsg(); err != nil { // make sure the name is OK
			return nil, err
		}
		input.query = query
	}

	// 6. Use the body writer, if requested.
	switch req.Pipeline {
	case "http", "https":
		if req.HTTPBodyFile {
			input.bodyFp = body
		}
	}

	// 7. Validate the span ID and the tags.
	if err := ptnoprpc.ValidateSpanID(req.SpanID); err != nil {
		return nil, err
	}
	for _, tag := range req.Tags {
		if err := ptnoprpc.ValidateTag(tag); err != nil {
			return nil, err
		}
	}

	return input, nil
}

// newPipelineHTTPRequest builds the HTTP request from the request options.
func newPipelineHTTPRequest(ctx context.Context, req *ptnoprpc.Request) (*http.Request, error) {
	// 1. Make sure the input is valid.
	if req.HTTPHost == "" {
		return nil, errors.New("http host is empty")
	}
	if req.HTTPMethod == "" {
		return nil, errors.New("http method is empty")
	}
	if req.HTTPScheme == "" {
		return nil, errors.New("http scheme is empty")
	}
	if req.URLPath == "" {
		return nil, errors.New("url path is empty")
	}

	// 2. Create the request.
	reqURL := (&url.URL{
		Scheme:   req.HTTPScheme,
		Host:     req.HTTPHost,
		Path:     req.URLPath,
		RawQuery: req.URLQuery,
	}).String()
	httpReq, err := http.NewRequestWithContext(ctx, req.HTTPMethod, reqURL, http.NoBody)
	if err != nil {
		return nil, err
	}

	// 3. Assign the optional headers.
	for _, h := range req.HTTPHeaders {
		key, value, ok := strings.Cut(h, ":")
		if !ok {
			return nil, fmt.Errorf("missing colon in header: %s", h)
		}
		httpReq.Header.Add(strings.TrimSpace(key), strings.TrimSpace(value))
	}
	return httpReq, nil
}

// errUnknownPipeline returns the error for an unknown pipeline name.
func errUnknownPipeline(name string) error {
	return fmt.Errorf("unknown pipeline name: %q", name)
}

// runPipeline runs the pipeline identified by input until completion and
// emits structured logs as a side effect.
func runPipeline(ctx context.Context, input *pipelineInput) error {
	// 1. Create the shared pipeline configuration.
	cfg := ptnop.NewConfig()
	cfg.SLogger = input.logger
	cfg.Dialer = input.env.Dialer

	// 2. Do something different depending on the pipeline name.
	switch input.name {
	case "dns-over-https":
		runtimex.Assert(input.tlsConfig != nil)
		runtimex.Assert(input.httpReq != nil)
		runtimex.Assert(input.httpReq.URL != nil)
		doh := ptnop.NewDNSOverHTTPSConnFunc(cfg, input.httpReq.URL.String())
		doh.OverrideHeader = input.httpReq.Header // possibly override request headers
		return runPipelineDNS(ctx, input, ptnop.Compose6(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewTLSHandshakeFunc(cfg, input.tlsConfig),
			ptnop.NewHTTPConnFunc(cfg),
			doh,
		))

	case "dns-over-tcp":
		return runPipelineDNS(ctx, input, ptnop.Compose4(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewDNSOverTCPConnFunc(cfg),
		))

	case "dns-over-tls":
		runtimex.Assert(input.tlsConfig != nil)
		return runPipelineDNS(ctx, input, ptnop.Compose5(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewTLSHandshakeFunc(cfg, input.tlsConfig),
			ptnop.NewDNSOverTLSConnFunc(cfg),
		))

	case "dns-over-udp":
		return runPipelineDNS(ctx, input, ptnop.Compose4(
			ptnop.NewConnectFunc(cfg, "udp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewDNSOverUDPConnFunc(cfg),
		))

	case "http":
		return runPipelineHTTP(ctx, input, ptnop.Compose4(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewHTTPConnFunc(cfg),
		))

	case "https":
		runtimex.Assert(input.tlsConfig != nil)
		return runPipelineHTTP(ctx, input, ptnop.Compose5(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewTLSHandshakeFunc(cfg, input.tlsConfig),
			ptnop.NewHTTPConnFunc(cfg),
		))

	case "tcp":
		result := ptnop.Compose3(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
		).Call(ctx, input.addrPort)
		if result.Err != nil {
			return logPipelineFailure(input.logger, "tcpPipeline", result.Err, 1)
		}
		result.V.Close() // we own the conn
		return nil

	case "tls":
		runtimex.Assert(input.tlsConfig != nil)
		result := ptnop.Compose4(
			ptnop.NewConnectFunc(cfg, "tcp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
			ptnop.NewTLSHandshakeFunc(cfg, input.tlsConfig),
		).Call(ctx, input.addrPort)
		if result.Err != nil {
			return logPipelineFailure(input.logger, "tlsPipeline", result.Err, 1)
		}
		result.V.Close() // we own the conn
		return nil

	default:
		runtimex.Assert(input.name == "stun")
		return runPipelineSTUN(ctx, input, ptnop.Compose3(
			ptnop.NewConnectFunc(cfg, "udp"),
			ptnop.NewObserveConnFunc(cfg),
			ptnop.NewCancelWatchFunc(),
		))
	}
}

// runPipelineHTTP dials, performs the round trip, and drains the body.
func runPipelineHTTP(ctx context.Context, input *pipelineInput,
	dialFunc ptnop.Func[netip.AddrPort, *ptnop.HTTPConn]) error {
	// 1. Dial the HTTP connection.
	httpConn := dialFunc.Call(ctx, input.addrPort)
	defer httpConn.Close()

	// 2. Perform the HTTP round trip.
	runtimex.Assert(input.httpReq != nil)
	runtimex.Assert(input.httpReq.URL != nil)
	resp, err := httpConn.RoundTrip(input.httpReq)
	if err != nil {
		return logPipelineFailure(input.logger, "httpRoundTrip", err, 1)
	}
	defer resp.Body.Close()

	// 3. Optionally cap the maximum response body size.
	maxSize := input.maxResponseBodySize
	reader := io.Reader(resp.Body)
	if maxSize > 0 {
		reader = io.LimitReader(reader, maxSize)
	}

	// 4. Drain the response body.
	count, err := io.Copy(input.bodyFp, reader)
	if input.httpBodyTimeoutIsOK && errors.Is(err, context.DeadlineExceeded) {
		input.logger.Info("sondaHttpResponseBodyTimeoutTolerated", slog.Int64("bodySize", count))
		err = nil // honor the user desire to ignore timeout errors
	}
	if err != nil {
		return logPipelineFailure(input.logger, "httpReadResponseBody", err, 1)
	}

	// 5. Let the user know when the body was possibly truncated.
	if maxSize > 0 && count == maxSize {
		input.logger.Info(
			"sondaHttpResponseBodyMaybeTruncated",
			slog.Int64("bodySize", count),
			slog.Int64("httpMaxResponseBodySize", maxSize),
		)
	}
	return nil
}

// runPipelineDNS dials and performs the DNS exchange.
func runPipelineDNS(ctx context.Context, input *pipelineInput,
	dialFunc ptnop.Func[netip.AddrPort, ptnop.DNSConn]) error {
	// 1. Dial the DNS connection.
	dnsConn := dialFunc.Call(ctx, input.addrPort)
	defer dnsConn.Close()

	// 2. Perform the DNS exchange.
	resp, err := dnsConn.Exchange(ctx, input.query)
	if err != nil {
		return logPipelineFailure(input.logger, "dnsExchange", err, 1)
	}

	// 3. Print records as expected by `./internal/scand/ptnopspool`.
	//
	// TODO(bassosimone): we may want to support logging other response types.
	if cnames, err := resp.RecordsCNAME(); err == nil {
		input.logger.Info("sondaDnsRecordsCNAME", slog.Any("dnsRecordsList", cnames))
	}
	if addrs, err := resp.RecordsA(); err == nil {
		input.logger.Info("sondaDnsRecordsA", slog.Any("dnsRecordsList", addrs))
	}
	if addrs, err := resp.RecordsAAAA(); err == nil {
		input.logger.Info("sondaDnsRecordsAAAA", slog.Any("dnsRecordsList", addrs))
	}
	return nil
}

// runPipelineSTUN dials and performs the STUN binding transaction.
func runPipelineSTUN(ctx context.Context, input *pipelineInput,
	dialFunc ptnop.Func[netip.AddrPort, ptnop.Result[net.Conn]]) error {
	// 1. Dial the UDP connection.
	res := dialFunc.Call(ctx, input.addrPort)
	if err := res.Err; err != nil {
		return logPipelineFailure(input.logger, "stunDial", err, 1)
	}
	conn := res.V
	defer conn.Close()

	// 2. Perform the exchange and log its events, like ptnop does for DNS.
	deadline, _ := ctx.Deadline()
	localAddr, remoteAddr := conn.LocalAddr().String(), conn.RemoteAddr().String()
	t0 := time.Now()
	input.logger.Debug("stunExchangeStart",
		slog.Time("deadline", deadline),
		slog.String("localAddr", localAddr),
		slog.String("protocol", "udp"),
		slog.String("remoteAddr", remoteAddr),
		slog.Time("t", t0),
	)
	xorAddr, operation, err := stunExchange(conn)
	t := time.Now()
	input.logger.Info("stunExchangeDone",
		slog.Time("deadline", deadline),
		slog.Any("err", err),
		slog.String("errClass", ptnop.DefaultErrClassifier().Classify(err)),
		slog.String("localAddr", localAddr),
		slog.String("protocol", "udp"),
		slog.String("remoteAddr", remoteAddr),
		slog.Time("t", t),
		slog.Time("t0", t0),
	)
	if err != nil {
		return logPipelineFailure(input.logger, operation, err, 1)
	}

	// 3. Log the reflexive address.
	input.logger.Info("stunBindingResult",
		slog.String("stunReflexiveAddr", xorAddr.IP.String()),
		slog.Int("stunReflexivePort", xorAddr.Port),
		slog.Time("t", t),
	)
	return nil
}

// stunExchange sends a binding request and returns the address in the response.
//
// On failure, it returns the name of the operation that failed and the error.
func stunExchange(conn net.Conn) (*stun.XORMappedAddress, string, error) {
	// 1. Build STUN binding request using pion/stun as codec.
	req := stun.MustBuild(stun.TransactionID, stun.BindingRequest)

	// 2. Write the binding request.
	if _, err := conn.Write(req.Raw); err != nil {
		return nil, "stunWriteBindingRequest", err
	}

	// 3. Read the binding response.
	buf := make([]byte, 1024)
	bytesRead, err := conn.Read(buf)
	if err != nil {
		return nil, "stunReadBindingResponse", err
	}

	// 4. Decode the response using pion/stun as codec.
	resp := new(stun.Message)
	resp.Raw = buf[:bytesRead]
	if err := resp.Decode(); err != nil {
		return nil, "stunDecodeBindingResponse", err
	}
	if reqTID, respTID := req.TransactionID, resp.TransactionID; reqTID != respTID {
		err := fmt.Errorf("stun: transaction ID mismatch: expected %q, got %q", reqTID, respTID)
		return nil, "stunDecodeBindingResponse", err
	}
	if rt := resp.Type; rt != stun.BindingSuccess {
		err := fmt.Errorf("stun: expected stun.BindingSuccess, got %v", rt)
		return nil, "stunDecodeBindingResponse", err
	}

	// 5. Extract the reflexive address.
	xorAddr := &stun.XORMappedAddress{}
	if err := xorAddr.GetFrom(resp); err != nil {
		return nil, "stunDecodeBindingResponse", err
	}
	return xorAddr, "", nil
}

// logPipelineFailure logs a sondaFailure event and returns the exit code.
func logPipelineFailure(logger pipelineSLogger, operation string, err error, exitCode int) error {
	logger.Error(
		"sondaFailure",
		slog.String("operation", operation),
		slog.Any("err", err),
		slog.String("errClass", ptnop.DefaultErrClassifier().Classify(err)),
		slog.Int("exitCode", exitCode),
	)
	return err
}
