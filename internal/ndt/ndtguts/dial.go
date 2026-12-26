// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/bassosimone/llws"
)

// Dialer abstracts over [*net.Dialer].
type Dialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// ServerEndpoint describes a ndt7 server endpoint.
//
// The zero value is not ready to use. Initialize all the mandatory fields.
type ServerEndpoint struct {
	// Host is the mandatory server hostname (or IP addr).
	Host string

	// HostHeaderOverride is the optional host header override.
	//
	// When empty, we use the Host value.
	HostHeaderOverride string

	// Path is the mandatory URL path to use.
	//
	// Valid values:
	//
	// - "ndt/v7/download" for the download subtest
	//
	// - "ndt/v7/upload" for the upload subtest
	Path string

	// Port is the optional port to use.
	//
	// When zero, we deduce the port from the Scheme.
	Port uint16

	// Query is the optional URL query to use.
	//
	// When empty, we send no query.
	Query url.Values

	// SNIOverride is the optional SNI override.
	//
	// When empty, we use the Host value.
	SNIOverride string

	// Scheme is the optional scheme.
	//
	// Valid values:
	//
	// - empty and "ws" selects cleartext WebSocket (port 80);
	//
	// - "wss" enables TLS (port 443).
	Scheme string

	// SkipVerify allows skipping the TLS certificate verification.
	SkipVerify bool

	// UserAgent is the optional user agent to use.
	UserAgent string
}

// Clone returns a deep copy of the [*ServerEndpoint].
func (e *ServerEndpoint) Clone() *ServerEndpoint {
	return &ServerEndpoint{
		Host:               e.Host,
		HostHeaderOverride: e.HostHeaderOverride,
		Path:               e.Path,
		Port:               e.Port,
		Query:              e.Query.Clone(),
		SNIOverride:        e.SNIOverride,
		Scheme:             e.Scheme,
		SkipVerify:         e.SkipVerify,
		UserAgent:          e.UserAgent,
	}
}

// DialTracer traces the events of [Dial].
//
// [Dial] calls the methods sequentially from the goroutine calling it.
//
// The [*ServerEndpoint] passed to OnDialStart is owned by the caller of
// [Dial] and the tracer MUST NOT modify it.
type DialTracer interface {
	OnDialStart(epnt *ServerEndpoint)
	OnDialDone()
	OnDialDeadline(deadline time.Time)
	OnDialTCPDialStart(addr string, port uint16)
	OnDialTCPDialErr(err error)
	OnDialTCPDialDone(conn net.Conn)
	OnDialSetConnCCAStart(cca string)
	OnDialSetConnCCAWarn(err error) // not fatal
	OnDialSetConnCCAErr(err error)
	OnDialSetConnCCADone()
	OnDialSetConnDeadlineStart(deadline time.Time)
	OnDialSetConnDeadlineErr(err error)
	OnDialSetConnDeadlineDone()
	OnDialTLSHandshakeStart(cfg *tls.Config)
	OnDialTLSHandshakeErr(err error)
	OnDialTLSHandshakeDone(state tls.ConnectionState)
	OnDialWebSocketUpgradeStart(target *url.URL, userAgent string)
	OnDialWebSocketUpgradeErr(err error)
	OnDialWebSocketUpgradeDone()
}

// Dial connects to the [*ServerEndpoint] and negotiates a ndt7 subtest.
//
// The cca is the TCP congestion control algorithm (e.g., "bbr"). When
// it is empty, we use the system default. See [MaybeSetConnCCA].
func Dial(
	ctx context.Context,
	dialer Dialer,
	epnt *ServerEndpoint,
	cca string,
	tracer DialTracer,
) (*llws.Conn, *SamplingConn, error) {
	// 1. Let the tracer know that the dial started and terminated.
	tracer.OnDialStart(epnt)
	defer tracer.OnDialDone()

	// 2. Interrupt dial at [DialTimeout] sharp.
	t0 := time.Now()
	deadline := t0.Add(DialTimeout)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	tracer.OnDialDeadline(deadline)

	// 3. Compute overrides.
	var (
		hostHeader = epnt.HostHeaderOverride
		sni        = epnt.SNIOverride
		port       = epnt.Port
		scheme     = epnt.Scheme
	)
	if hostHeader == "" {
		hostHeader = epnt.Host
	}
	if sni == "" {
		sni = epnt.Host
	}
	if scheme == "" {
		scheme = "ws"
	}
	switch {
	case port == 0 && scheme == "ws":
		port = 80
	case port == 0 && scheme == "wss":
		port = 443
	}

	// 4. TCP connect
	tracer.OnDialTCPDialStart(epnt.Host, port)
	addrport := net.JoinHostPort(epnt.Host, strconv.Itoa(int(port)))
	conn, err := dialer.DialContext(ctx, "tcp", addrport)
	if err != nil {
		tracer.OnDialTCPDialErr(err)
		return nil, nil, fmt.Errorf("Dial: %w", err)
	}
	tracer.OnDialTCPDialDone(conn)

	// 5. Maybe set the congestion control algorithm
	if cca != "" {
		tracer.OnDialSetConnCCAStart(cca)
		if err := MaybeSetConnCCA(conn, cca); err != nil {
			switch {
			case errors.Is(err, ErrCCANotRegistered):
				fallthrough
			case errors.Is(err, ErrCCANotAllowed): // tolerated
				tracer.OnDialSetConnCCAWarn(err)
			default:
				tracer.OnDialSetConnCCAErr(err)
				conn.Close()
				return nil, nil, fmt.Errorf("Dial: %w", err)
			}
		}
		tracer.OnDialSetConnCCADone()
	}

	// 6. Set handshake+upgrade deadline
	tracer.OnDialSetConnDeadlineStart(deadline)
	if err := conn.SetDeadline(deadline); err != nil {
		conn.Close()
		tracer.OnDialSetConnDeadlineErr(err)
		return nil, nil, fmt.Errorf("Dial: %w", err)
	}
	tracer.OnDialSetConnDeadlineDone()

	// 7. Wrap conn to collect application-level stats.
	counters := &SamplingConnCounters{}
	samplingConn := NewSamplingConn(conn, counters)
	conn = samplingConn

	// 8. Optional TLS handshake.
	//
	// Note: ndt-server is http/1.1 only but we offer h2 to produce
	// a more common and typically looking handshake
	if scheme == "wss" {
		tcfg := &tls.Config{
			InsecureSkipVerify: epnt.SkipVerify,
			NextProtos:         []string{"h2", "http/1.1"},
			ServerName:         sni,
		}
		tracer.OnDialTLSHandshakeStart(tcfg)
		tconn := tls.Client(conn, tcfg)
		if err := tconn.HandshakeContext(ctx); err != nil {
			tracer.OnDialTLSHandshakeErr(err)
			conn.Close()
			return nil, nil, fmt.Errorf("Dial: %w", err)
		}
		state := tconn.ConnectionState()
		if p := state.NegotiatedProtocol; p != "http/1.1" && p != "" {
			err := fmt.Errorf("ndt7 does not support %s", p)
			tracer.OnDialTLSHandshakeErr(err)
			conn.Close()
			return nil, nil, fmt.Errorf("Dial: %w", err)
		}
		tracer.OnDialTLSHandshakeDone(state)
		conn = tconn
	}

	// 9. Perform the WS upgrade.
	target := &url.URL{
		Scheme:   scheme,
		Host:     hostHeader,
		Path:     epnt.Path,
		RawQuery: epnt.Query.Encode(),
	}
	subprotocol := []string{Subprotocol}
	tracer.OnDialWebSocketUpgradeStart(target, epnt.UserAgent)
	req, err := llws.NewClientUpgradeRequest(ctx, target.String(), subprotocol)
	if err != nil {
		tracer.OnDialWebSocketUpgradeErr(err)
		conn.Close()
		return nil, nil, fmt.Errorf("Dial: %w", err)
	}
	if epnt.UserAgent != "" {
		req.Header.Set("User-Agent", epnt.UserAgent)
	}
	wsconn, err := llws.NewClientConn(conn, req)
	if err != nil {
		tracer.OnDialWebSocketUpgradeErr(err)
		conn.Close()
		return nil, nil, fmt.Errorf("Dial: %w", err)
	}
	tracer.OnDialWebSocketUpgradeDone()

	// 10. Clear the deadline and return
	conn.SetDeadline(time.Time{})
	return wsconn, samplingConn, nil
}
