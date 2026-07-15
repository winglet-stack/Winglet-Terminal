package render

import (
	"strconv"

	"wingletterminal/internal/domain"
)

// StyledTextSegment is a piece of render-layer text with a portable ANSI style.
// UI adapters can join the segments after translating each style.
type StyledTextSegment struct {
	Text  string
	Style ANSIStyle
}

// PlainPointsComposite renders a Task's Overview points cell without colour.
// The On-Time Bonus is revealed only after it has actually been paid.
func PlainPointsComposite(t domain.Task) string {
	if !showsEarnedOnTimeBonus(t) {
		return PlainPointsCompositeParts(t.Points, 0)
	}
	return PlainPointsCompositeParts(t.Points, t.OnTimeBonus)
}

// PointsComposite returns the styled pieces for a Task's Overview points cell.
// Base/total points use the points tone; an earned On-Time Bonus uses green.
func PointsComposite(t domain.Task) []StyledTextSegment {
	if !showsEarnedOnTimeBonus(t) {
		return PointsCompositeParts(t.Points, 0)
	}
	return PointsCompositeParts(t.Points, t.OnTimeBonus)
}

// PlainPointsCompositeParts renders a `total [base +bonus]` cell from a frozen
// base and earned bonus without colour: the composite when a bonus was paid,
// else the base alone (ADR-0010). It underlies the Overview cell and the Weekly
// Review completed row, which both work from raw base/bonus figures.
func PlainPointsCompositeParts(base, bonus int) string {
	if bonus <= 0 {
		return strconv.Itoa(base)
	}
	return strconv.Itoa(base+bonus) +
		" [" + strconv.Itoa(base) + " +" + strconv.Itoa(bonus) + "]"
}

// PointsCompositeParts returns the styled pieces for a `total [base +bonus]`
// cell built from a frozen base and earned bonus: gold total/base with a green
// bonus, or the base alone in gold when no bonus was paid (a late finish).
func PointsCompositeParts(base, bonus int) []StyledTextSegment {
	pointsStyle := ANSIStyle{Foreground: FieldTone(FieldTonePoints)}
	if bonus <= 0 {
		return []StyledTextSegment{{Text: strconv.Itoa(base), Style: pointsStyle}}
	}
	return []StyledTextSegment{
		{Text: strconv.Itoa(base+bonus) + " [" + strconv.Itoa(base) + " ", Style: pointsStyle},
		{Text: "+" + strconv.Itoa(bonus), Style: ANSIStyle{Foreground: SignalTone(1)}},
		{Text: "]", Style: pointsStyle},
	}
}

func showsEarnedOnTimeBonus(t domain.Task) bool {
	return t.State == domain.LifecycleDone && t.OnTimeBonus > 0
}
