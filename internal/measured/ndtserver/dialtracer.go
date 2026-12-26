// SPDX-License-Identifier: GPL-3.0-or-later

package ndtserver

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/url"
	"time"

	"github.com/bassosimone/safeconn"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
)

// dialTracer implements [ndtguts.DialTracer] for a single [ndtguts.Dial].
//
// Each stage (tcpDial, tlsHandshake, wsUpgrade) emits a Start and a Done
// event. The Done event carries the stage start time as "t0" and "err",
// which is null on success. We fold the Err callbacks into Done events.
//
// No mutex because [ndtguts.Dial] calls the methods sequentially.
//
// Use [newDialTracer] to construct.
type dialTracer struct {
	logger *slog.Logger

	// t0 is when the current stage started.
	t0 time.Time
}

var _ ndtguts.DialTracer = &dialTracer{}

// newDialTracer creates a [*dialTracer] where name is the subtest name (e.g.,
// "download"), which we add to each event as "subtest".
func newDialTracer(logger *slog.Logger, name string) *dialTracer {
	return &dialTracer{logger: logger.With(slog.String("subtest", name))}
}

// stageStart logs the start of a stage and saves its start time.
func (t *dialTracer) stageStart(event string, attrs ...any) {
	t.t0 = time.Now()
	t.logger.Info(event, append(attrs, slog.Time("t", t.t0))...)
}

// stageDone logs the end of the stage started by [*dialTracer.stageStart],
// at warning level when err is not nil.
func (t *dialTracer) stageDone(event string, err error, attrs ...any) {
	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelWarn
	}
	attrs = append(attrs,
		slog.Any("err", err),
		slog.Time("t", time.Now()),
		slog.Time("t0", t.t0))
	t.logger.Log(context.Background(), level, event, attrs...)
}

// OnDialStart implements [ndtguts.DialTracer].
//
// We do not log the query, which may contain an access token.
func (t *dialTracer) OnDialStart(epnt *ndtguts.ServerEndpoint) {
	t.logger.Debug("dialStart",
		slog.String("host", epnt.Host),
		slog.String("hostHeaderOverride", epnt.HostHeaderOverride),
		slog.String("path", epnt.Path),
		slog.Int64("port", int64(epnt.Port)),
		slog.String("scheme", epnt.Scheme),
		slog.Bool("skipVerify", epnt.SkipVerify),
		slog.String("sniOverride", epnt.SNIOverride),
		slog.Time("t", time.Now()),
		slog.String("userAgent", epnt.UserAgent))
}

// OnDialDone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialDone() {
	t.logger.Debug("dialDone", slog.Time("t", time.Now()))
}

// OnDialDeadline implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialDeadline(deadline time.Time) {
	t.logger.Debug("dialDeadline",
		slog.Time("deadline", deadline),
		slog.Time("t", time.Now()))
}

// OnDialTCPDialStart implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTCPDialStart(addr string, port uint16) {
	t.stageStart("tcpDialStart",
		slog.String("addr", addr),
		slog.Int64("port", int64(port)))
}

// OnDialTCPDialErr implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTCPDialErr(err error) {
	t.stageDone("tcpDialDone", err)
}

// OnDialTCPDialDone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTCPDialDone(conn net.Conn) {
	t.stageDone("tcpDialDone", nil,
		slog.String("localAddr", safeconn.LocalAddr(conn)),
		slog.String("remoteAddr", safeconn.RemoteAddr(conn)))
}

// OnDialSetConnCCAStart implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnCCAStart(cca string) {
	t.logger.Debug("setConnCCAStart",
		slog.String("cca", cca),
		slog.Time("t", time.Now()))
}

// OnDialSetConnCCAWarn implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnCCAWarn(err error) {
	t.logger.Warn("setConnCCAWarn",
		slog.Any("err", err),
		slog.Time("t", time.Now()))
}

// OnDialSetConnCCAErr implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnCCAErr(err error) {
	t.logger.Warn("setConnCCADone",
		slog.Any("err", err),
		slog.Time("t", time.Now()))
}

// OnDialSetConnCCADone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnCCADone() {
	t.logger.Debug("setConnCCADone",
		slog.Any("err", nil),
		slog.Time("t", time.Now()))
}

// OnDialSetConnDeadlineStart implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnDeadlineStart(deadline time.Time) {
	t.logger.Debug("setConnDeadlineStart",
		slog.Time("deadline", deadline),
		slog.Time("t", time.Now()))
}

// OnDialSetConnDeadlineErr implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnDeadlineErr(err error) {
	t.logger.Warn("setConnDeadlineDone",
		slog.Any("err", err),
		slog.Time("t", time.Now()))
}

// OnDialSetConnDeadlineDone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialSetConnDeadlineDone() {
	t.logger.Debug("setConnDeadlineDone",
		slog.Any("err", nil),
		slog.Time("t", time.Now()))
}

// OnDialTLSHandshakeStart implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTLSHandshakeStart(cfg *tls.Config) {
	t.stageStart("tlsHandshakeStart",
		slog.Any("tlsOfferedProtocols", cfg.NextProtos),
		slog.String("tlsServerName", cfg.ServerName),
		slog.Bool("tlsSkipVerify", cfg.InsecureSkipVerify))
}

// OnDialTLSHandshakeErr implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTLSHandshakeErr(err error) {
	t.stageDone("tlsHandshakeDone", err)
}

// OnDialTLSHandshakeDone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialTLSHandshakeDone(state tls.ConnectionState) {
	t.stageDone("tlsHandshakeDone", nil,
		slog.String("tlsCipherSuite", tls.CipherSuiteName(state.CipherSuite)),
		slog.String("tlsNegotiatedProtocol", state.NegotiatedProtocol),
		slog.String("tlsServerName", state.ServerName),
		slog.String("tlsVersion", tls.VersionName(state.Version)))
}

// OnDialWebSocketUpgradeStart implements [ndtguts.DialTracer].
//
// We do not log the query, which may contain an access token.
func (t *dialTracer) OnDialWebSocketUpgradeStart(target *url.URL, userAgent string) {
	redacted := *target
	redacted.RawQuery = ""
	t.stageStart("wsUpgradeStart",
		slog.String("url", redacted.String()),
		slog.String("userAgent", userAgent))
}

// OnDialWebSocketUpgradeErr implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialWebSocketUpgradeErr(err error) {
	t.stageDone("wsUpgradeDone", err)
}

// OnDialWebSocketUpgradeDone implements [ndtguts.DialTracer].
func (t *dialTracer) OnDialWebSocketUpgradeDone() {
	t.stageDone("wsUpgradeDone", nil)
}
