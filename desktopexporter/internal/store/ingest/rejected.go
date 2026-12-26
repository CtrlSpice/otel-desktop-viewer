package ingest

import (
	"maps"
	"slices"
)

// Rejection is one item an ingest would not write, identified by its ordinal in
// the batch walk so the caller can find the payload again.
type Rejection struct {
	Ordinal int
	Reason  error
}

// Rejected reports the items an ingest could not write, in walk order. A
// non-empty Rejected is not an error: the batch landed without them.
type Rejected struct {
	Items []Rejection
}

// NewRejected builds a Rejected ordered by ascending ordinal.
func NewRejected(byOrdinal map[int]error) Rejected {
	if len(byOrdinal) == 0 {
		return Rejected{}
	}
	ordinals := slices.Sorted(maps.Keys(byOrdinal))
	out := Rejected{Items: make([]Rejection, 0, len(ordinals))}
	for _, o := range ordinals {
		out.Items = append(out.Items, Rejection{Ordinal: o, Reason: byOrdinal[o]})
	}
	return out
}

// Count is how many items were refused.
func (r Rejected) Count() int { return len(r.Items) }

// Reason is why the first refused item was refused, for a one-line summary.
// Nil when nothing was refused.
func (r Rejected) Reason() error {
	if len(r.Items) == 0 {
		return nil
	}
	return r.Items[0].Reason
}

// Reasons counts the distinct reasons, so a caller can say "412 already stored,
// 1 invalid UTF-8 string" rather than picking one and dropping the rest.
func (r Rejected) Reasons() map[string]int {
	out := map[string]int{}
	for _, item := range r.Items {
		out[item.Reason.Error()]++
	}
	return out
}
