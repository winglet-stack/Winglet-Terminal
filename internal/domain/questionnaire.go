package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrInvalidLikert is returned when a Questionnaire answer is neither a known
// verbal anchor nor an integer on the fixed 1–5 scale (ADR-0001).
var ErrInvalidLikert = errors.New("invalid questionnaire answer")

// likertScale is the fixed verbal anchors in ascending order, each at its 1-based
// position on the 1–5 scale (none=1 … critical=5). The wording and order are part
// of the deterministic, offline contract (ADR-0001). It is the single source of
// the anchor set: likertAnchors (the parse lookup) and LikertAnchors (the ordered
// picker labels) both derive from it.
var likertScale = []string{"none", "low", "some", "high", "critical"}

// likertAnchors maps each verbal anchor to its 1–5 score, derived from likertScale
// so there is one source of truth. ParseLikert maps an answer by static lookup —
// no NLP, no model, no network.
var likertAnchors = func() map[string]int {
	m := make(map[string]int, len(likertScale))
	for i, a := range likertScale {
		m[a] = i + 1
	}
	return m
}()

// LikertAnchors returns the verbal anchors in ascending 1–5 order, for building
// the guided Questionnaire pickers in a UI. Each label maps to its score through
// ParseLikert, so callers route selections through the same deterministic path
// rather than hard-coding scores (ADR-0001). The returned slice is a copy.
func LikertAnchors() []string {
	out := make([]string, len(likertScale))
	copy(out, likertScale)
	return out
}

// ParseLikert maps one Questionnaire answer to a 1–5 driver score. It accepts a
// verbal anchor (none/low/some/high/critical, case-insensitively) or the bare
// number 1–5; both "high" and "4" yield 4. Anything else — an empty answer, an
// out-of-range number, or an unknown word — is rejected with ErrInvalidLikert
// and a message naming the offending input.
func ParseLikert(answer string) (int, error) {
	s := strings.ToLower(strings.TrimSpace(answer))
	if s == "" {
		return 0, fmt.Errorf("%w: answer must not be empty", ErrInvalidLikert)
	}
	if n, ok := likertAnchors[s]; ok {
		return n, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n < 1 || n > 5 {
			return 0, fmt.Errorf("%w: %q is outside the 1–5 range", ErrInvalidLikert, answer)
		}
		return n, nil
	}
	return 0, fmt.Errorf("%w: %q is not a 1–5 number or anchor (none/low/some/high/critical)", ErrInvalidLikert, answer)
}

// Driver identifies which Task driver a Questionnaire question elicits.
type Driver int

const (
	DriverImportance Driver = iota
	DriverComplexity
)

// Question is one fixed Likert prompt and the driver it sets. The set is static
// and ordered (see Questionnaire); expressiveness comes from editing this list,
// not from interpreting free text (ADR-0001).
type Question struct {
	Driver Driver
	Prompt string
}

// Questionnaire returns the fixed, ordered set of questions asked when creating
// a Task: just Importance and Complexity (ADR-0009, ADR-0010). The former
// cost-of-delay, goal-alignment, and impact questions are gone — Importance is a
// single Likert input and Urgency is no longer asked at all; it is computed from
// the Scheduled Deadline and Complexity at read time (ADR-0009).
func Questionnaire() []Question {
	return []Question{
		{DriverImportance, "Importance — how much does this matter to its goal?"},
		{DriverComplexity, "Complexity — how big a job is this (work/time)?"},
	}
}
