// SPDX-License-Identifier: GPL-3.0-or-later

// Package scheduler contains code to schedule workflows.
package scheduler

import (
	"math/rand/v2"
	"time"
)

// NextRun computes the next run time of a workflow with the given cadence.
//
// The algorithm for doing so is brutally simple:
//
//  1. determine the expected delay value based on the cadence treating
//     any unknown cadence value as "@daily".
//
//  2. extract an exponential distribution sample with expected
//     value equal to the expected value and clamp it so that
//     the lower bound is 10% of the expected value and the upper
//     bound is 250% of the expected value (thus restricting the
//     sampling between ~10p and ~90p).
//
//  3. return now plus the clamped delay.
func NextRun(cadence string, now time.Time) time.Time {
	// (1)
	var expected float64
	switch cadence {
	case "@frequent":
		expected = float64(5 * time.Minute)
	case "@hourly/4":
		expected = float64(15 * time.Minute)
	case "@hourly":
		expected = float64(time.Hour)
	case "@daily/4":
		expected = float64(6 * time.Hour)
	default:
		expected = float64(24 * time.Hour)
	}

	// (2)
	minSample, maxSample := expected/10, expected*2.5
	sample := rand.ExpFloat64() * expected
	sample = max(minSample, min(maxSample, sample))

	// (3)
	return now.Add(time.Duration(sample))
}
