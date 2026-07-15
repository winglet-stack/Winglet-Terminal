package render

import (
	"testing"

	"wingletterminal/internal/domain"
)

func TestIdentityHueIsDeterministicAndCycles(t *testing.T) {
	palette := IdentityPalette()
	if len(palette) == 0 {
		t.Fatal("identity palette must not be empty")
	}
	for i, want := range palette {
		if got := IdentityHue(i); got != want {
			t.Fatalf("IdentityHue(%d) = %q, want %q", i, got, want)
		}
	}
	if got, want := IdentityHue(len(palette)), palette[0]; got != want {
		t.Fatalf("IdentityHue should cycle: got %q, want %q", got, want)
	}
	if got, want := IdentityHue(-1), palette[0]; got != want {
		t.Fatalf("IdentityHue(-1) = %q, want %q", got, want)
	}
}

func TestIdentityPaletteExcludesSignalingRamp(t *testing.T) {
	signals := map[ANSI256]bool{}
	for _, c := range SignalingRamp() {
		signals[c] = true
	}
	for _, c := range IdentityPalette() {
		if signals[c] {
			t.Fatalf("identity palette includes signaling colour %q", c)
		}
	}
}

func TestTaskTintStaysInGoalFamily(t *testing.T) {
	if got := TaskTint(0, 0); got != "69" {
		t.Fatalf("first task tint for first Goal = %q, want first family tint", got)
	}
	if got := TaskTint(0, 3); got != "69" {
		t.Fatalf("task tint should cycle within the family, got %q", got)
	}
	if got := TaskTint(1, 1); got != "141" {
		t.Fatalf("second Goal second tint = %q, want next shade in second family", got)
	}
	if got := TaskTint(-1, -1); got != TaskTint(0, 0) {
		t.Fatalf("negative indexes should clamp to first family and first task")
	}
}

func TestSignalToneClampsToGreenYellowRedRamp(t *testing.T) {
	cases := []struct {
		score int
		want  ANSI256
	}{
		{0, "34"},
		{1, "34"},
		{2, "118"},
		{3, "220"},
		{4, "208"},
		{5, "196"},
		{6, "196"},
	}
	for _, c := range cases {
		if got := SignalTone(c.score); got != c.want {
			t.Fatalf("SignalTone(%d) = %q, want %q", c.score, got, c.want)
		}
	}
}

func TestDueToneUsesUrgencyBands(t *testing.T) {
	cases := []struct {
		name    string
		urgency float64
		overdue bool
		want    ANSI256
	}{
		{"below yellow", 1.99, false, "34"},
		{"yellow boundary", DueToneYellowAt, false, "220"},
		{"below orange", 2.99, false, "220"},
		{"orange boundary", DueToneOrangeAt, false, "208"},
		{"high urgency", 5.0, false, "208"},
		{"overdue wins", 1.0, true, "196"},
	}
	for _, c := range cases {
		if got := DueTone(c.urgency, c.overdue); got != c.want {
			t.Fatalf("%s: DueTone(%v, %v) = %q, want %q", c.name, c.urgency, c.overdue, got, c.want)
		}
	}
}

func TestDepthTonesFallOffByHierarchy(t *testing.T) {
	if got := DepthTone(DepthGoal); got != "231" {
		t.Fatalf("Goal depth tone = %q, want bright white", got)
	}
	if got := DepthTone(DepthProject); got != "250" {
		t.Fatalf("Project depth tone = %q, want lighter grey", got)
	}
	if got := DepthTone(DepthTask); got != "245" {
		t.Fatalf("Task depth tone = %q, want grey", got)
	}
}

func TestFieldTones(t *testing.T) {
	cases := []struct {
		kind FieldToneKind
		want ANSI256
	}{
		{FieldTonePoints, "220"},
		{FieldToneDue, "214"},
		{FieldToneWager, "208"},
		{FieldToneCount, "245"},
	}
	for _, c := range cases {
		if got := FieldTone(c.kind); got != c.want {
			t.Fatalf("FieldTone(%d) = %q, want %q", c.kind, got, c.want)
		}
	}
}

func TestProgressBarTonesStayNeutral(t *testing.T) {
	fill := ProgressBarFillTone()
	track := ProgressBarTrackTone()
	if fill == track {
		t.Fatalf("progress fill and track tones should differ")
	}
	if track == SelectionStyle().Background {
		t.Fatalf("progress track tone %q should not match selection background", track)
	}

	reserved := map[ANSI256]bool{}
	for _, c := range SignalingRamp() {
		reserved[c] = true
	}
	for _, c := range IdentityPalette() {
		reserved[c] = true
	}
	for _, c := range []ANSI256{fill, track} {
		if reserved[c] {
			t.Fatalf("progress tone %q must stay out of signaling and identity hues", c)
		}
	}
}

func TestProjectHeaderStyleIsSubtleAndBelowSelection(t *testing.T) {
	project := ProjectHeaderStyle()
	if project.Foreground != "" || project.Background != "236" || project.Bold || project.Faint {
		t.Fatalf("project header style should be a restrained background-only bar: %+v", project)
	}
	if project.Background == SelectionStyle().Background {
		t.Fatalf("project header background should not match selection background %q", project.Background)
	}
}

func TestTaskModuleStyleIsQuieterThanProjectHeaderAndSelection(t *testing.T) {
	module := TaskModuleStyle()
	if module.Foreground != "" || module.Background != "235" || module.Bold || module.Faint {
		t.Fatalf("task module style should be a quiet background-only inset: %+v", module)
	}
	if module.Background == ProjectHeaderStyle().Background {
		t.Fatalf("task module background should not match project header background %q", module.Background)
	}
	if module.Background == SelectionStyle().Background {
		t.Fatalf("task module background should not match selection background %q", module.Background)
	}
}

func TestSelectionAndClosedTaskStyles(t *testing.T) {
	selection := SelectionStyle()
	if selection.Foreground != "231" || selection.Background != "237" || !selection.Bold {
		t.Fatalf("selection style should be bright white on a dark bar and bold: %+v", selection)
	}
	closed := ClosedTaskStyle()
	if closed.Foreground != "244" || !closed.Faint {
		t.Fatalf("closed task style should desaturate rows: %+v", closed)
	}
}

func TestTaskStatusChipMapping(t *testing.T) {
	cases := []struct {
		state domain.Lifecycle
		chip  string
		style ANSIStyle
	}{
		{domain.LifecycleToDo, "[To Do]", ANSIStyle{Foreground: "39"}},
		{domain.LifecycleInProgress, "[In Progress]", ANSIStyle{Foreground: "220"}},
		{domain.LifecycleDone, "[Done]", ANSIStyle{Foreground: "34"}},
		{domain.LifecycleAbandoned, "[Abandoned]", ANSIStyle{Foreground: "244", Faint: true}},
	}
	for _, c := range cases {
		if got := PlainTaskStatusChip(c.state); got != c.chip {
			t.Fatalf("PlainTaskStatusChip(%s) = %q, want %q", c.state.Label(), got, c.chip)
		}
		chip, style := TaskStatusChip(c.state)
		if chip != c.chip || style != c.style {
			t.Fatalf("TaskStatusChip(%s) = %q, %+v; want %q, %+v",
				c.state.Label(), chip, style, c.chip, c.style)
		}
	}
}

func TestWagerTaskTitleMapping(t *testing.T) {
	identity := ANSI256("69")
	timeWager := &domain.Wager{Kind: domain.WagerTime, Outcome: domain.WagerPending}
	dateWager := &domain.Wager{Kind: domain.WagerDate, Outcome: domain.WagerPending}
	settledWager := &domain.Wager{Kind: domain.WagerTime, Outcome: domain.WagerWon}

	cases := []struct {
		name      string
		wager     *domain.Wager
		wantPlain string
		wantStyle ANSIStyle
	}{
		{
			name:      "active time wager",
			wager:     timeWager,
			wantPlain: "★ [+] Draft proposal",
			wantStyle: ANSIStyle{Foreground: FieldTone(FieldToneWager), Bold: true},
		},
		{
			name:      "active date wager",
			wager:     dateWager,
			wantPlain: "[+] Draft proposal",
			wantStyle: ANSIStyle{Foreground: FieldTone(FieldTonePoints), Bold: true},
		},
		{
			name:      "no wager",
			wager:     nil,
			wantPlain: "[+] Draft proposal",
			wantStyle: ANSIStyle{Foreground: identity},
		},
		{
			name:      "settled wager",
			wager:     settledWager,
			wantPlain: "[+] Draft proposal",
			wantStyle: ANSIStyle{Foreground: identity},
		},
	}

	for _, c := range cases {
		if got := PlainWagerTaskTitle("[+] Draft proposal", c.wager); got != c.wantPlain {
			t.Fatalf("%s: PlainWagerTaskTitle = %q, want %q", c.name, got, c.wantPlain)
		}
		gotPlain, gotStyle := WagerTaskTitle("[+] Draft proposal", c.wager, identity)
		if gotPlain != c.wantPlain || gotStyle != c.wantStyle {
			t.Fatalf("%s: WagerTaskTitle = %q, %+v; want %q, %+v",
				c.name, gotPlain, gotStyle, c.wantPlain, c.wantStyle)
		}
	}

	if got := PlainWagerTaskTitle("    [+] Draft proposal", timeWager); got != " ★ [+] Draft proposal" {
		t.Fatalf("indented time wager title = %q, want star inside existing indent", got)
	}
}
