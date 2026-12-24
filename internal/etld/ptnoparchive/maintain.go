// SPDX-License-Identifier: GPL-3.0-or-later

package ptnoparchive

import "errors"

// Maintain compresses the closed days and then removes the old days.
//
// It removes the old days even if compression fails: a likely cause of
// failure is a full disk, and removing the old days frees space.
//
// Returns the joined errors of both steps.
//
// This method is concurrency safe. It serializes with [*Pipeline.Ingest],
// so that it does not compress or remove a daily file while a span is
// being appended to it.
func (p *Pipeline) Maintain() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errors.Join(p.compressClosedDays(), p.expireOldDays())
}
