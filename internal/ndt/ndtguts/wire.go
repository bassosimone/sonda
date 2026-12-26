// SPDX-License-Identifier: GPL-3.0-or-later

package ndtguts

import (
	"time"

	"github.com/bassosimone/sockopt"
)

// WireMessage is a message exchanged over the wire.
//
// Note: the order of fields MUST NOT be changed to avoid breaking BigQuery.
type WireMessage struct {
	AppInfo        *WireAppInfo        `json:",omitempty"`
	BBRInfo        *WireBBRInfo        `json:",omitempty"`
	TCPInfo        *WireTCPInfo        `json:",omitempty"`
	ConnectionInfo *WireConnectionInfo `json:",omitempty"`
}

// WireConnectionInfo contains information about the connection.
//
// Note: the order of fields MUST NOT be changed to avoid breaking BigQuery.
type WireConnectionInfo struct {
	Client    string `json:",omitempty"`
	Server    string `json:",omitempty"`
	UUID      string `json:",omitempty"`
	StartTime time.Time
}

// WireAppInfo contains application-level measurement results.
//
// Note: the order of fields MUST NOT be changed to avoid breaking BigQuery.
type WireAppInfo struct {
	ElapsedTime int64 `json:",omitempty"`
	NumBytes    int64 `json:",omitempty"`
}

// WireBBRInfo contains a bbr_info snapshot.
//
// Note: the order of fields MUST NOT be changed to avoid breaking BigQuery.
type WireBBRInfo struct {
	BW          int64  `json:",omitempty"`
	MinRTT      uint32 `json:",omitempty"`
	PacingGain  uint32 `json:",omitempty"`
	CwndGain    uint32 `json:",omitempty"`
	ElapsedTime int64  `json:",omitempty"`
}

// NewWireBBRInfo constructs a new [*WireBBRInfo].
func NewWireBBRInfo(elapsedTime time.Duration, info *sockopt.BBRInfo) *WireBBRInfo {
	return &WireBBRInfo{
		BW:          int64(info.BW),
		MinRTT:      info.MinRTT,
		PacingGain:  info.PacingGain,
		CwndGain:    info.CwndGain,
		ElapsedTime: int64(elapsedTime / time.Microsecond),
	}
}

// WireTCPInfo contains a tcp_info snapshot.
//
// Note: the order of fields MUST NOT be changed to avoid breaking BigQuery.
type WireTCPInfo struct {
	State         uint8  `json:",omitempty"`
	CAState       uint8  `json:",omitempty"`
	Retransmits   uint8  `json:",omitempty"`
	Probes        uint8  `json:",omitempty"`
	Backoff       uint8  `json:",omitempty"`
	Options       uint8  `json:",omitempty"`
	WScale        uint8  `json:",omitempty"`
	AppLimited    uint8  `json:",omitempty"`
	RTO           uint32 `json:",omitempty"`
	ATO           uint32 `json:",omitempty"`
	SndMSS        uint32 `json:",omitempty"`
	RcvMSS        uint32 `json:",omitempty"`
	Unacked       uint32 `json:",omitempty"`
	Sacked        uint32 `json:",omitempty"`
	Lost          uint32 `json:",omitempty"`
	Retrans       uint32 `json:",omitempty"`
	Fackets       uint32 `json:",omitempty"`
	LastDataSent  uint32 `json:",omitempty"`
	LastAckSent   uint32 `json:",omitempty"`
	LastDataRecv  uint32 `json:",omitempty"`
	LastAckRecv   uint32 `json:",omitempty"`
	PMTU          uint32 `json:",omitempty"`
	RcvSsThresh   uint32 `json:",omitempty"`
	RTT           uint32 `json:",omitempty"`
	RTTVar        uint32 `json:",omitempty"`
	SndSsThresh   uint32 `json:",omitempty"`
	SndCwnd       uint32 `json:",omitempty"`
	AdvMSS        uint32 `json:",omitempty"`
	Reordering    uint32 `json:",omitempty"`
	RcvRTT        uint32 `json:",omitempty"`
	RcvSpace      uint32 `json:",omitempty"`
	TotalRetrans  uint32 `json:",omitempty"`
	PacingRate    int64  `json:",omitempty"`
	MaxPacingRate int64  `json:",omitempty"`
	BytesAcked    int64  `json:",omitempty"`
	BytesReceived int64  `json:",omitempty"`
	SegsOut       int32  `json:",omitempty"`
	SegsIn        int32  `json:",omitempty"`
	NotsentBytes  uint32 `json:",omitempty"`
	MinRTT        uint32 `json:",omitempty"`
	DataSegsIn    uint32 `json:",omitempty"`
	DataSegsOut   uint32 `json:",omitempty"`
	DeliveryRate  int64  `json:",omitempty"`
	BusyTime      int64  `json:",omitempty"`
	RWndLimited   int64  `json:",omitempty"`
	SndBufLimited int64  `json:",omitempty"`
	Delivered     uint32 `json:",omitempty"`
	DeliveredCE   uint32 `json:",omitempty"`
	BytesSent     int64  `json:",omitempty"`
	BytesRetrans  int64  `json:",omitempty"`
	DSackDups     uint32 `json:",omitempty"`
	ReordSeen     uint32 `json:",omitempty"`
	ElapsedTime   int64  `json:",omitempty"`
	RcvOooPack    uint32 `json:",omitempty"`
	SndWnd        uint32 `json:",omitempty"`
}

// NewWireTCPInfo constructs a new [*WireTCPInfo].
func NewWireTCPInfo(elapsedTime time.Duration, info *sockopt.TCPInfo) *WireTCPInfo {
	return &WireTCPInfo{
		State:         info.State,
		CAState:       info.CAState,
		Retransmits:   info.Retransmits,
		Probes:        info.Probes,
		Backoff:       info.Backoff,
		Options:       info.Options,
		WScale:        info.WScale,
		AppLimited:    info.AppLimited,
		RTO:           info.RTO,
		ATO:           info.ATO,
		SndMSS:        info.SndMSS,
		RcvMSS:        info.RcvMSS,
		Unacked:       info.Unacked,
		Sacked:        info.Sacked,
		Lost:          info.Lost,
		Retrans:       info.Retrans,
		Fackets:       info.Fackets,
		LastDataSent:  info.LastDataSent,
		LastAckSent:   info.LastAckSent,
		LastDataRecv:  info.LastDataRecv,
		LastAckRecv:   info.LastAckRecv,
		PMTU:          info.PMTU,
		RcvSsThresh:   info.RcvSsThresh,
		RTT:           info.RTT,
		RTTVar:        info.RTTVar,
		SndSsThresh:   info.SndSsThresh,
		SndCwnd:       info.SndCwnd,
		AdvMSS:        info.AdvMSS,
		Reordering:    info.Reordering,
		RcvRTT:        info.RcvRTT,
		RcvSpace:      info.RcvSpace,
		TotalRetrans:  info.TotalRetrans,
		PacingRate:    int64(info.PacingRate),
		MaxPacingRate: int64(info.MaxPacingRate),
		BytesAcked:    int64(info.BytesAcked),
		BytesReceived: int64(info.BytesReceived),
		SegsOut:       int32(info.SegsOut),
		SegsIn:        int32(info.SegsIn),
		NotsentBytes:  info.NotsentBytes,
		MinRTT:        info.MinRTT,
		DataSegsIn:    info.DataSegsIn,
		DataSegsOut:   info.DataSegsOut,
		DeliveryRate:  int64(info.DeliveryRate),
		BusyTime:      int64(info.BusyTime),
		RWndLimited:   int64(info.RWndLimited),
		SndBufLimited: int64(info.SndBufLimited),
		Delivered:     info.Delivered,
		DeliveredCE:   info.DeliveredCE,
		BytesSent:     int64(info.BytesSent),
		BytesRetrans:  int64(info.BytesRetrans),
		DSackDups:     info.DSackDups,
		ReordSeen:     info.ReordSeen,
		ElapsedTime:   int64(elapsedTime / time.Microsecond),
		RcvOooPack:    info.RcvOooPack,
		SndWnd:        info.SndWnd,
	}
}
