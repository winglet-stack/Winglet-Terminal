package render

// ANSI256 is a portable ANSI-256 colour code, stored as the decimal string that
// Lipgloss and termenv accept.
type ANSI256 string

// ANSIStyle is a small render-layer style primitive. UI adapters can translate
// it into their own styling system without making render depend on a TUI package.
type ANSIStyle struct {
	Foreground ANSI256
	Background ANSI256
	Bold       bool
	Faint      bool
}

var identityFamilies = [][]ANSI256{
	{"63", "69", "75", "111"},
	{"99", "105", "141", "147"},
	{"39", "45", "81", "87"},
	{"135", "171", "177", "183"},
	{"27", "33", "75", "111"},
	{"129", "165", "201", "207"},
	{"60", "66", "102", "109"},
	{"24", "30", "37", "44"},
}

var identityPalette = func() []ANSI256 {
	out := make([]ANSI256, len(identityFamilies))
	for i, family := range identityFamilies {
		out[i] = family[0]
	}
	return out
}()

var signalingRamp = []ANSI256{"34", "118", "220", "208", "196"}

// Due-in urgency band thresholds (ADR-0016). Below yellow is green; at orange and
// above is the Complexity trigger-day hardline.
const (
	DueToneYellowAt = 2.0
	DueToneOrangeAt = 3.0
)

// IdentityPalette returns the curated Goal/Category identity hues. The palette
// intentionally avoids the green/yellow/red signaling ramp used for 1-5 scores.
func IdentityPalette() []ANSI256 {
	out := make([]ANSI256, len(identityPalette))
	copy(out, identityPalette)
	return out
}

// IdentityHue returns the deterministic identity hue for an insertion-order
// index, cycling when the palette is exhausted.
func IdentityHue(index int) ANSI256 {
	if index < 0 {
		index = 0
	}
	return identityPalette[index%len(identityPalette)]
}

// TaskTint returns a deterministic shade in the Goal's hue family. taskIndex is
// expected to be stable within a Goal's rendered task order.
func TaskTint(goalIndex, taskIndex int) ANSI256 {
	if goalIndex < 0 {
		goalIndex = 0
	}
	if taskIndex < 0 {
		taskIndex = 0
	}
	family := identityFamilies[goalIndex%len(identityFamilies)]
	if len(family) == 1 {
		return family[0]
	}
	return family[1+(taskIndex%(len(family)-1))]
}

// SignalingRamp returns the full 1-5 green -> yellow -> red score ramp.
func SignalingRamp() []ANSI256 {
	out := make([]ANSI256, len(signalingRamp))
	copy(out, signalingRamp)
	return out
}

// SignalTone maps a 1-5 score to the shared green -> yellow -> red ramp. Values
// outside the range clamp so callers can safely pass live computed scores.
func SignalTone(score int) ANSI256 {
	if score < 1 {
		score = 1
	}
	if score > 5 {
		score = 5
	}
	return signalingRamp[score-1]
}

// DueTone maps a computed EffectiveUrgency value to the Due-in signaling band.
// Overdue deadlines always stay red, regardless of the numeric urgency.
func DueTone(urgency float64, overdue bool) ANSI256 {
	switch {
	case overdue:
		return signalingRamp[4]
	case urgency >= DueToneOrangeAt:
		return signalingRamp[3]
	case urgency >= DueToneYellowAt:
		return signalingRamp[2]
	default:
		return signalingRamp[0]
	}
}

type DepthLevel int

const (
	DepthGoal DepthLevel = iota
	DepthProject
	DepthTask
)

// DepthTone maps hierarchy depth to a white -> grey falloff.
func DepthTone(level DepthLevel) ANSI256 {
	switch level {
	case DepthGoal:
		return "231"
	case DepthProject:
		return "250"
	default:
		return "245"
	}
}

type FieldToneKind int

const (
	FieldTonePoints FieldToneKind = iota
	FieldToneDue
	FieldToneWager
	FieldToneCount
)

// FieldTone returns the fixed semantic tone for non-identity, non-score fields.
func FieldTone(kind FieldToneKind) ANSI256 {
	switch kind {
	case FieldTonePoints:
		return "220"
	case FieldToneDue:
		return "214"
	case FieldToneWager:
		return "208"
	default:
		return "245"
	}
}

// ProgressBarFillTone and ProgressBarTrackTone keep progress in the neutral
// metric lane. Contrast comes from brightness, not signaling or identity hues.
func ProgressBarFillTone() ANSI256 {
	return "250"
}

func ProgressBarTrackTone() ANSI256 {
	return "238"
}

// ProjectHeaderStyle gives Overview project headers a restrained tile bar. It is
// darker than the selection background so the cursor treatment remains dominant.
func ProjectHeaderStyle() ANSIStyle {
	return ANSIStyle{Background: "236"}
}

// TaskModuleStyle gives an expanded Overview Task a quieter inset tile. It stays
// below the Project header and selection backgrounds in prominence.
func TaskModuleStyle() ANSIStyle {
	return ANSIStyle{Background: "235"}
}

// SelectionStyle is hue-independent so the cursor remains visible on any row.
func SelectionStyle() ANSIStyle {
	return ANSIStyle{Foreground: "231", Background: "237", Bold: true}
}

// ClosedTaskStyle desaturates terminal Task rows regardless of identity hue.
func ClosedTaskStyle() ANSIStyle {
	return ANSIStyle{Foreground: "244", Faint: true}
}
