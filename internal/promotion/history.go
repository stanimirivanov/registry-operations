package promotion

import (
	"cmp"
	"regexp"
	"slices"
	"time"
)

// AttemptID identifies a numbered attempt within an Operations run.
// Both numbers start at one.
type AttemptID struct {
	Run     uint64 `json:"run"`
	Attempt uint64 `json:"attempt"`
}

// Observation identifies one Operations event. Attempts may preserve an
// unknown actor or time as an empty string. Readback requires both.
type Observation struct {
	AttemptID
	Actor              string `json:"actor"`
	Time               string `json:"time"`
	OperationsRevision string `json:"operationsRevision"`
}

// Attempt lists disjoint role outcomes. An interrupted attempt may lack
// observations for some roles.
type Attempt struct {
	Observation
	Copied []string `json:"copied"`
	Reused []string `json:"reused"`
	Failed []string `json:"failed"`
}

// Readback identifies the observation supporting the completed mapping
// and the SHA-256 digest of its evidence.
type Readback struct {
	Observation
	Evidence string `json:"evidence"`
}

// Original reports only the explicitly linked completion attempt.
// Later readback can establish the mapping without identifying that attempt.
func (r Result) Original() (Observation, bool) { return r.original, r.original.Run != 0 }

// Readback returns the recorded verification, or a zero value without evidence.
func (r Result) Readback() Readback { return r.readback }

// Attempts returns a caller-owned copy of the recorded history in custody order.
func (r Result) Attempts() []Attempt {
	history := slices.Clone(r.attempts)
	for i, a := range history {
		history[i].Copied = slices.Clone(a.Copied)
		history[i].Reused = slices.Clone(a.Reused)
		history[i].Failed = slices.Clone(a.Failed)
	}
	return history
}

var (
	revision = regexp.MustCompile(`^[0-9a-f]{40}$`)
	actor    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
)

func (o Observation) valid() bool {
	return o.Run != 0 && o.Attempt != 0 && revision.MatchString(o.OperationsRevision) &&
		(o.Actor == "" || actor.MatchString(o.Actor))
}

// Missing effects are possible on interrupted attempts. A role cannot be
// both copied and reused, repeated, or outside this request.
func (a Attempt) validEffects(mappings [4]Mapping) bool {
	remaining := make(map[string]bool)
	for _, m := range mappings {
		remaining[m.Role] = true
	}
	for _, group := range [][]string{a.Copied, a.Reused, a.Failed} {
		if group == nil {
			return false
		}
		for _, role := range group {
			if !remaining[role] {
				return false
			}
			delete(remaining, role)
		}
	}
	return true
}

func (r record) history(mappings [4]Mapping) (Observation, error) {
	read := r.Completion.Readback
	observed, err := time.Parse(time.RFC3339, read.Time)
	if r.Attempts == nil || err != nil || !read.valid() || read.Actor == "" || !digest.MatchString(read.Evidence) {
		return Observation{}, ErrRecord
	}
	var original Observation
	type event struct {
		AttemptID
		at time.Time
	}
	var timeline []event
	seen := make(map[AttemptID]bool)
	for _, a := range r.Attempts {
		if !a.valid() || seen[a.AttemptID] || !a.validEffects(mappings) {
			return Observation{}, ErrRecord
		}
		seen[a.AttemptID] = true
		var started time.Time
		if a.Time != "" {
			started, err = time.Parse(time.RFC3339, a.Time)
			if err != nil {
				return Observation{}, ErrRecord
			}
			timeline = append(timeline, event{a.AttemptID, started})
		}
		if a.AttemptID == read.AttemptID && (len(a.Failed) != 0 || a.OperationsRevision != read.OperationsRevision ||
			a.Actor != "" && a.Actor != read.Actor) {
			return Observation{}, ErrRecord
		}
		if id := r.Completion.Original; id != nil && a.AttemptID == *id {
			if len(a.Copied)+len(a.Reused) != len(mappings) ||
				a.Run == read.Run && a.Attempt > read.Attempt ||
				a.Time != "" && started.After(observed) {
				return Observation{}, ErrRecord
			}
			original = a.Observation
		}
	}
	// Compare known times across gaps without changing custody order.
	// Stable sorting keeps readback after the start of its own attempt.
	timeline = append(timeline, event{read.AttemptID, observed})
	slices.SortStableFunc(timeline, func(a, b event) int {
		return cmp.Or(cmp.Compare(a.Run, b.Run), cmp.Compare(a.Attempt, b.Attempt))
	})
	for i := 1; i < len(timeline); i++ {
		if timeline[i].Run == timeline[i-1].Run && timeline[i].at.Before(timeline[i-1].at) {
			return Observation{}, ErrRecord
		}
	}
	if r.Completion.Original != nil && original.Run == 0 {
		return Observation{}, ErrRecord
	}
	return original, nil
}
