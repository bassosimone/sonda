// SPDX-License-Identifier: GPL-3.0-or-later

// Package ndtarchival contains the ndt7 archival data format.
package ndtarchival

import (
	"net"
	"runtime/debug"
	"slices"
	"strconv"
	"time"

	"github.com/bassosimone/sonda/internal/common/buildcfg"
	"github.com/bassosimone/sonda/internal/ndt/ndtguts"
)

// Result mirrors the NDT7Result archived by m-lab/ndt-server, such
// that the existing tooling can process the results we write.
//
// We keep the semantics of the fields: Server* is the server endpoint and
// Client* is the client endpoint, regardless of which side we are.
//
// See https://github.com/m-lab/ndt-server/blob/main/data/result.go.
type Result struct {
	GitShortCommit string
	Version        string

	ServerIP   string
	ServerPort int
	ClientIP   string
	ClientPort int

	StartTime time.Time
	EndTime   time.Time

	Upload   *Subtest `json:",omitempty"`
	Download *Subtest `json:",omitempty"`
}

// Subtest mirrors the ArchivalData archived by m-lab/ndt-server.
//
// ServerMeasurements contains the server measurements and ClientMeasurements
// the client measurements, regardless of which side we are. The ElapsedTime of
// the local measurements is relative to StartTime, i.e., the time when the
// measurement started (see [NewLocalMeasurements]).
//
// See https://github.com/m-lab/ndt-server/blob/main/ndt7/model/archivaldata.go.
type Subtest struct {
	UUID               string
	StartTime          time.Time
	EndTime            time.Time
	ServerMeasurements []*ndtguts.WireMessage
	ClientMeasurements []*ndtguts.WireMessage
}

// NewResult creates a [*Result] for the given client-side connection.
func NewResult(conn net.Conn) *Result {
	result := &Result{
		GitShortCommit: gitShortCommit(),
		Version:        buildcfg.Version,
	}
	result.ServerIP, result.ServerPort = splitAddrPort(conn.RemoteAddr())
	result.ClientIP, result.ClientPort = splitAddrPort(conn.LocalAddr())
	return result
}

// gitShortCommit returns the short commit hash with which we were built, if known.
func gitShortCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			return setting.Value[:min(7, len(setting.Value))]
		}
	}
	return ""
}

// splitAddrPort splits a possibly-nil [net.Addr] into address and port.
func splitAddrPort(addr net.Addr) (string, int) {
	if addr == nil {
		return "", 0
	}
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "", 0
	}
	portnum, _ := strconv.Atoi(port)
	return host, portnum
}

// NewLocalMeasurements converts the local samples into ndt7 measurements sorted by
// time, where numBytes selects the counter to use for AppInfo.NumBytes.
func NewLocalMeasurements(
	sample0 *ndtguts.ConnIOSample,
	ioSamples []*ndtguts.ConnIOSample,
	kernelSamples []*ndtguts.KernelStatsSample,
	numBytes func(sample *ndtguts.ConnIOSample) int64,
) []*ndtguts.WireMessage {
	type entry struct {
		message *ndtguts.WireMessage
		time    time.Time
	}
	var entries []entry

	for _, sample := range ioSamples {
		elapsed := sample.Time.Sub(sample0.Time)
		entries = append(entries, entry{
			message: &ndtguts.WireMessage{
				AppInfo: &ndtguts.WireAppInfo{
					ElapsedTime: int64(elapsed / time.Microsecond),
					NumBytes:    numBytes(sample) - numBytes(sample0),
				},
			},
			time: sample.Time,
		})
	}

	for _, sample := range kernelSamples {
		elapsed := sample.Time.Sub(sample0.Time)
		message := &ndtguts.WireMessage{}
		if sample.BBRInfo != nil {
			message.BBRInfo = ndtguts.NewWireBBRInfo(elapsed, sample.BBRInfo)
		}
		if sample.TCPInfo != nil {
			message.TCPInfo = ndtguts.NewWireTCPInfo(elapsed, sample.TCPInfo)
		}
		if message.BBRInfo == nil && message.TCPInfo == nil {
			continue
		}
		entries = append(entries, entry{message: message, time: sample.Time})
	}

	slices.SortStableFunc(entries, func(a, b entry) int {
		return a.time.Compare(b.time)
	})
	messages := make([]*ndtguts.WireMessage, 0, len(entries))
	for _, e := range entries {
		messages = append(messages, e.message)
	}
	return messages
}
