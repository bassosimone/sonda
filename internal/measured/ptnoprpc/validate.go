// SPDX-License-Identifier: GPL-3.0-or-later

package ptnoprpc

import (
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// TagKeys contains the allowed tag keys, sorted.
//
// The set is closed because tags become top-level keys of each event, so an
// arbitrary key could conflict with an event key (e.g., "err").
var TagKeys = []string{
	"reflexiveAddrV4",
	"reflexiveAddrV6",
}

// ValidateTag returns nil when tag has the form KEY=VALUE and KEY is in [TagKeys].
func ValidateTag(tag string) error {
	key, _, ok := strings.Cut(tag, "=")
	if !ok {
		return fmt.Errorf("tag %q: missing '='", tag)
	}
	if !slices.Contains(TagKeys, key) {
		return fmt.Errorf("tag %q: key must be one of %s", tag, strings.Join(TagKeys, ", "))
	}
	return nil
}

// ValidateSpanID returns nil when spanID is empty or is a UUIDv7 in canonical form. We require
// the canonical form so that each span ID has a single representation.
func ValidateSpanID(spanID string) error {
	if len(spanID) <= 0 {
		return nil
	}
	value, err := uuid.Parse(spanID)
	if err != nil {
		return fmt.Errorf("span ID %q: %w", spanID, err)
	}
	if value.Version() != 7 || value.String() != spanID {
		return fmt.Errorf("span ID %q: not a UUIDv7 in canonical form", spanID)
	}
	return nil
}
