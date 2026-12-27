// SPDX-License-Identifier: GPL-3.0-or-later

// Package measured contains the `sonda-measured` policy that every
// command running the measured servers must share.
package measured

// NdtMaxConns is the maximum number of concurrent ndt conns.
//
// We serve a single conn because concurrent ndt tests would
// compete for the bandwidth and disturb each other.
const NdtMaxConns = 1
