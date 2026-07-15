// Package tui is Winglet Terminal's persistent, full-screen Bubble Tea front-end
// (ADR-0006). It is the no-args default when stdout is an interactive terminal;
// the CLI in package main stays as the scriptable fallback. Issue 011 laid the
// shell (three-tab chrome, read-only Goals list, save-on-quit seam). This slice
// (Issue 012) makes the Goals spine interactive: first-run onboarding, creating
// Goals with `n`, and drilling into a Goal's own screen that lists its Tasks in
// Planning-Horizon buckets (ADR-0008). Task creation now lives only in the in-goal
// Create tab: choose a Project, then answer the deterministic questionnaire. This
// slice (Issue 014) completes the core loop: a Task detail screen (third drill-in
// frame) with lifecycle transitions, single-active-task enforcement (ADR-0007), and a
// once-a-second status-bar live timer that recomputes elapsed without writing or
// saving and stops when nothing runs. This slice (Issue 015) adds the analytic
// views: the canonical global Matrix tab (four Lipgloss quadrants from
// State.Matrix), a per-goal Eisenhower overlay on the Goal screen (the same
// classification filtered to that Goal's Tasks), and wager badges on bucketed
// list rows — all render-time projections of existing domain output, no new
// scoring path (ADR-0002, ADR-0008). This slice (Issue 016) fills the Review tab:
// a read-only, scrollable Weekly Review rendered from State.WeeklyReviewSummary
// into four sections (finished Tasks, Points earned, Wagers settled, carry-over)
// inside a Bubbles viewport — pure presentation that mutates and saves nothing.
// This slice (Issue 017) wires interactive Wager placement onto the Task detail:
// `w` opens a small form (kind → stake → target) that calls PlaceTimeWager /
// PlaceDateWager over the shipped escrow domain — adding no new wager rules. A
// successful placement reserves escrow, updates the status-bar balance and the
// Task badge, and autosaves; every domain rejection (closed Task, an already-active
// Wager, insufficient available points, an invalid stake/target) is shown inline
// with no points moved.
//
// Architecture is Elm-style (Model/Update/View). The package imports domain and
// render; it never imports storage — persistence reaches it only as the injected
// save callback, preserving ADR-0003's one-way dependency arrow.
package tui

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

// Run starts the Bubble Tea program over the given State and blocks until the
// user quits. save is the capped-save seam (main's commitState): quitting runs
// it once so the last open work interval is capped and the data file is durable
// (ADR-0006). Any save error is surfaced to the caller for the CLI to print.
func Run(state *domain.State, clock domain.Clock, save func() error) error {
	final, err := tea.NewProgram(newModel(state, clock, save), tea.WithAltScreen()).Run()
	if err != nil {
		return err
	}
	if m, ok := final.(model); ok {
		return m.saveErr
	}
	return nil
}

// tab is one of the three top-level views (ADR-0008: Goals is the navigation
// spine; Matrix and Review are whole-life views).
type tab int

const (
	tabGoals tab = iota
	tabMatrix
	tabReview
)

func (t tab) label() string {
	switch t {
	case tabMatrix:
		return "Matrix"
	case tabReview:
		return "Review"
	default:
		return "Goals"
	}
}

// workspaceTab is one of the nested surfaces inside a Goal's per-goal workspace
// (ADR-0012). Drilling into a Goal opens this strip — Overview is the Projects
// accordion grid, Create is the chat-style typed creation flow, Board is the
// project-scoped Task Board (kanban), and Analytics holds the per-goal matrix
// overlay, progress, and completion totals.
type workspaceTab int

const (
	wsOverview workspaceTab = iota
	wsCreate
	wsBoard
	wsAnalytics
)

// workspaceTabs is the fixed left-to-right order of the per-goal workspace strip.
// The numeric quick-jump keys, the Tab/h/l cycle wrap, and the tab bar all derive
// from this one slice so a fourth (or later) tab can never drift the wrap modulo.
var workspaceTabs = []workspaceTab{wsOverview, wsCreate, wsBoard, wsAnalytics}

func (t workspaceTab) label() string {
	switch t {
	case wsCreate:
		return "Create"
	case wsBoard:
		return "Board"
	case wsAnalytics:
		return "Analytics"
	default:
		return "Overview"
	}
}

// inputMode is which (if any) single-line text capture is active. While it is not
// inputNone, key presses build the title buffer instead of driving navigation, so
// typing a Goal called "quit" does not quit (Ctrl+C always does — see Update).
type goalHomeFocus int

const (
	goalHomeFocusList goalHomeFocus = iota
	goalHomeFocusQuota
)

type inputMode int

const (
	inputNone    inputMode = iota
	inputOnboard           // first-run: name the first Goal before the list exists
	inputNewGoal           // `n` on the Goal list: name an additional Goal
	inputProject           // inline Project tile in the Goal Overview accordion
)

// frame is one level of the drill-in stack above the active tab's root
// (ADR-0012: Goal table → per-goal workspace). Its active nested tab lives in
// model.wsTab. Esc pops the frame.
type frame struct {
	goalID int // the Goal whose workspace this frame shows
}

// model is the whole TUI state: a projection over the shared domain.State plus
// the navigation chrome. Views read State live; they do not copy it.
type model struct {
	state *domain.State
	clock domain.Clock
	save  func() error

	active tab
	stack  []frame // drill-in frames above the active tab root; empty == depth 1

	// wsTab is the active nested tab inside a Goal's per-goal workspace (ADR-0012).
	// It is meaningful only while drilled into a Goal; it resets to Overview each
	// time a Goal is entered.
	wsTab workspaceTab

	// boardProjectID is the Project the Task Board tab currently scopes to (Issue
	// 080). It is presentational and not persisted: entering the Board defaults it
	// to the Goal's General/first Project, the `[`/`]` switcher cycles it, and it is
	// re-defaulted when the Board is entered for a different Goal.
	boardProjectID int

	// boardCol and boardRowMem are the Task Board's single 2D cursor (Issue 081),
	// both presentational and not persisted. boardCol is the focused column index
	// into boardColumns; boardRowMem[i] is the remembered row index within column i,
	// and the focused column's entry is the live selected row. Left/Right move
	// boardCol (skipping empty columns), Up/Down move the focused column's remembered
	// row, and returning to a column restores its remembered row (clamped).
	boardCol    int
	boardRowMem [boardColumnCount]int

	// boardArmed, boardChipSel and boardRejectConfirm drive the Board's inline
	// flip-out transition switch (Issue 082), mirroring the Overview State switch.
	// boardArmed is true when the selected card's transition chips are flipped out;
	// boardChipSel is the highlighted chip index (only In-Review has two chips);
	// boardRejectConfirm is the one-step confirm gate before a destructive
	// In-Review → To-Do reject. All three are presentational and not persisted, and
	// clear whenever the cursor moves or the Board is re-entered.
	boardArmed         bool
	boardChipSel       int
	boardRejectConfirm bool

	goalHomeFocus goalHomeFocus

	selected       int       // cursor index into ListGoals on the Goal list
	taskSel        int       // cursor index into the Overview accordion's visible rows
	inputMode      inputMode // active text capture, if any
	input          string    // the title buffer while inputMode != inputNone
	dueErr         string    // inline error for the Task-detail Due Date capture, "" when clear
	notice         string    // transient non-blocking notice shown on noticeGoalID's Goal screen
	noticeGoalID   int
	quotaNotice    string
	quotaMenu      *quotaMenu
	projectInput   *projectCreateForm
	titleEditor    *taskTitleEditForm
	deadlineEditor *taskDeadlineEditForm

	wager  *wagerForm  // the Wager placement form while open, else nil
	create *createForm // the in-goal chat-style Create flow, bound to the workspace Goal

	// overviewExpanded tracks which Project rows are expanded in the Goal Overview
	// accordion. It is keyed by Project id and survives tab switches while the app
	// runs, but it is purely presentational and not persisted.
	overviewExpanded map[int]bool

	// taskInspectorsExpanded tracks which Task rows have their Inspector tier open
	// in the Goal Overview. It is presentational and not persisted.
	taskInspectorsExpanded map[int]bool

	// taskStateEditorsExpanded tracks which Inspector State rows have their
	// transition picker open. It is presentational and not persisted.
	taskStateEditorsExpanded      map[int]bool
	taskStateTransitionSelections map[int]int

	// reviewPanes are the three scrollable Weekly Review panes — Completed, Daily
	// Quota, Wagers settled (Issue 084) — and reviewFocus is the index of the one
	// currently focused. They are a read-only projection of State.WeeklyReviewSummary:
	// content is refreshed when the Review tab is entered or the window resizes, and
	// is never written back. reviewFocus resets to Completed on each tab entry.
	reviewPanes [reviewPaneCount]viewport.Model
	reviewFocus int

	// reviewMode selects the Review tab's body: the Lists three-pane report
	// (default) or the read-only Trends dashboard. switchTab(tabReview) resets it
	// so Review always opens on Lists.
	reviewMode reviewMode
	// reviewTrendsAuxIdx is the ephemeral Toggle Menu highlight in Trends mode.
	// It resets when entering Trends and is not persisted.
	reviewTrendsAuxIdx int
	// reviewTrendsSettingsOpen and reviewTrendsSettingsRow drive the Trends-local
	// preference sub-panel. The row is presentational; flips write TrendsConfig.
	reviewTrendsSettingsOpen bool
	reviewTrendsSettingsRow  int

	// ticking is true while the once-a-second live-timer ticker is scheduled
	// (ADR-0007). It guards against starting a second ticker, so exactly one tick
	// is ever in flight no matter how often Tasks start/resume.
	ticking bool

	backgroundFrame int

	width  int
	height int

	saveErr error
}

// tickMsg is delivered once a second while a Task is running; it carries no data
// and triggers no domain write or save — it only prompts a repaint so the
// status-bar stopwatch advances (ADR-0007).
type tickMsg time.Time

// tick schedules a single one-second timer. It is (re)issued only while a Task is
// actively running, so the ticker stops on its own when nothing is running.
func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

type backgroundTickMsg time.Time

const backgroundFrameInterval = 180 * time.Millisecond

func backgroundTick() tea.Cmd {
	return tea.Tick(backgroundFrameInterval, func(t time.Time) tea.Msg {
		return backgroundTickMsg(t)
	})
}

func newModel(state *domain.State, clock domain.Clock, save func() error) model {
	m := model{state: state, clock: clock, save: save, active: tabGoals}
	// The Review panes scroll with ↑/↓ + j/k when focused (Issue 084); each is framed
	// by its own bordered box in renderReviewBody, so they carry no viewport padding.
	for i := range m.reviewPanes {
		m.reviewPanes[i] = viewport.New(0, 0)
	}
	// First run with no Goals opens onboarding (ADR-0008); otherwise the Goal
	// list. Onboarding is just a forced first-Goal capture — once one exists the
	// app behaves like any later run.
	if len(state.Goals) == 0 {
		m.inputMode = inputOnboard
	}
	m.ensureQuotaDayNotice()
	return m
}

// depth is the current navigation depth: 1 at a tab root, deeper once drill-in
// frames exist. Esc is only legal (and only pops) when depth > 1.
func (m model) depth() int { return 1 + len(m.stack) }

// Init starts the cosmetic background loop. A freshly loaded State never has an
// open work interval, so the task timer stays off until the user starts one.
func (m model) Init() tea.Cmd { return backgroundTick() }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureQuotaDayNotice()
		m.syncReview()
		return m, nil

	case backgroundTickMsg:
		m.backgroundFrame++
		m.ensureQuotaDayNotice()
		return m, backgroundTick()

	case tickMsg:
		// Keep the single ticker alive only while a Task is running; otherwise let
		// it lapse. The tick performs no domain write and no save (ADR-0007); the
		// repaint that recomputes the stopwatch is View's job.
		if _, ok := m.runningTask(); ok {
			return m, tick()
		}
		m.ticking = false
		return m, nil

	case tea.KeyMsg:
		if m.quotaNotice != "" {
			m.quotaNotice = ""
		}
		// Ctrl+C always quits, even mid-text-entry, so a user is never trapped in
		// onboarding (where `q` is a literal title character).
		if msg.Type == tea.KeyCtrlC {
			m.saveErr = m.save()
			return m, tea.Quit
		}
		if m.wager != nil {
			return m.updateWager(msg)
		}
		if m.inputMode == inputProject {
			return m.updateProjectInput(msg)
		}
		if m.titleEditor != nil {
			return m.updateTaskTitleEditor(msg)
		}
		if m.deadlineEditor != nil {
			return m.updateTaskDeadlineEditor(msg)
		}
		if m.inputMode != inputNone {
			return m.updateInput(msg)
		}
		// On the Create tab the typed chat flow owns the keyboard — every key (a
		// digit Importance answer, a letter, even `q`) is field input, never
		// navigation — so it is routed before the nav vocabulary. Ctrl+C above is the
		// one escape hatch; Tab and Esc are handled inside updateCreate (Issue 028).
		if m.inWorkspaceRoot() && m.wsTab == wsCreate {
			return m.updateCreate(m.stack[len(m.stack)-1].goalID, msg)
		}
		return m.updateNav(msg)
	}
	return m, nil
}

// updateInput builds the title buffer for onboarding and new-Goal capture. Enter
// submits (creates the Goal, autosaves, lands on the list — ADR-0006); Esc
// cancels, except onboarding cannot be escaped while no Goal exists yet.
func (m model) updateInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		title := strings.TrimSpace(m.input)
		if title == "" {
			return m, nil // ignore an empty submit; keep capturing
		}
		g, err := m.state.AddGoal(title, m.clock)
		if err != nil {
			return m, nil // AddGoal only rejects empties, already guarded above
		}
		m.saveErr = m.save()
		m.input = ""
		m.inputMode = inputNone
		m.active = tabGoals
		m.selectGoal(g.ID) // land with the new Goal highlighted
		return m, nil

	case tea.KeyEsc:
		if m.inputMode == inputOnboard {
			return m, nil // no list to fall back to yet
		}
		m.input = ""
		m.inputMode = inputNone
		return m, nil

	case tea.KeyBackspace:
		if r := []rune(m.input); len(r) > 0 {
			m.input = string(r[:len(r)-1])
		}
		return m, nil

	case tea.KeySpace:
		m.input += " "
		return m, nil

	case tea.KeyRunes:
		m.input += string(msg.Runes)
		return m, nil
	}
	return m, nil
}

// armTicker schedules the live timer if it is not already running, so exactly one
// tick is ever in flight. The returned command is nil when a ticker is already
// scheduled.
func (m *model) armTicker() tea.Cmd {
	if m.ticking {
		return nil
	}
	m.ticking = true
	return tick()
}

// runningTask returns an actively-timing Task, if any. Multiple no-wager or
// Date-wagered Tasks may run together; the status bar shows the first live one.
func (m model) runningTask() (domain.Task, bool) {
	for _, t := range m.state.ListTasks() {
		if t.IsRunning() {
			return t, true
		}
	}
	return domain.Task{}, false
}

// switchTab moves to t and resets the drill-in stack: tabs are top-level, so you
// cannot stay drilled into the tab you just left.
func (m *model) switchTab(t tab) {
	if t == m.active {
		return
	}
	if m.active == tabReview && t != tabReview {
		m.reviewMode = reviewModeLists
	}
	m.active = t
	m.stack = nil
	m.taskSel = 0
	m.wsTab = wsOverview
	m.create = nil
	if t == tabGoals {
		m.ensureQuotaDayNotice()
	}
	// Re-read the Weekly Review on entry so it reflects the latest State, defaulting
	// focus to the Completed pane and every pane scrolled to the top (Issues 016, 084).
	if t == tabReview {
		m.reviewFocus = reviewPaneCompleted
		m.resetReviewTrends()
		m.syncReview()
		for i := range m.reviewPanes {
			m.reviewPanes[i].GotoTop()
		}
	}
}

func (m *model) ensureQuotaDayNotice() {
	if m.state == nil {
		return
	}
	changed := false
	for _, record := range m.state.EnsureQuotaDay(m.clock.Now()) {
		changed = true
		if record.Penalty > 0 {
			m.quotaNotice = fmt.Sprintf("Quota missed yesterday: -%d pts", record.Penalty)
		}
	}
	if changed {
		m.saveErr = m.save()
	}
}

// setWorkspaceTab switches the nested workspace strip to t, lazily arming the
// chat-style Create flow when landing on the Create tab so the typed state machine
// (and the live form panel) is ready for the next keystroke (Issue 028). A pending
// Create flow for the same Goal is preserved across tab toggles; switching Goals is
// handled separately (the flow is reset when a Goal is entered).
func (m *model) setWorkspaceTab(t workspaceTab, goalID int) {
	m.wsTab = t
	if t == wsCreate && (m.create == nil || m.create.goalID != goalID) {
		m.create = newCreateForm(goalID)
	}
	if t == wsBoard {
		m.ensureBoardProject(goalID)
		m.resetBoardCursor(goalID)
	}
}

// cycleWorkspaceTab advances the nested strip by delta, wrapping over all of the
// workspace tabs (both the bias and the modulo come from len(workspaceTabs) so the
// backward wrap can never drift), arming the landing tab's per-tab state.
func (m *model) cycleWorkspaceTab(delta, goalID int) {
	n := len(workspaceTabs)
	next := workspaceTab((int(m.wsTab) + delta + n) % n)
	m.setWorkspaceTab(next, goalID)
}

// selectGoal points the list cursor at the Goal with the given id (no-op if it is
// gone), used after creating a Goal so the new one is highlighted.
func (m *model) selectGoal(id int) {
	for i, g := range m.state.ListGoals() {
		if g.ID == id {
			m.selected = i
			return
		}
	}
}

// clampSelected keeps the cursor within [0, n) so a stale index never indexes out
// of range when the list is read.
func (m *model) clampSelected(n int) {
	if m.selected >= n {
		m.selected = n - 1
	}
	if m.selected < 0 {
		m.selected = 0
	}
}

func (m model) View() string {
	// Before the first WindowSizeMsg the terminal size is unknown; render a plain
	// body so launch never panics on a zero width.
	width := m.width
	if width < 1 {
		width = 80
	}

	tabBar := m.renderTabBar(width)
	status := m.renderStatusBar(width)
	hint := m.renderHint(width)
	body := m.renderBody()

	// Fill the gap between the tab bar and the pinned hint+status so the chrome
	// stays at the bottom on every screen (ADR-0006: stable panes).
	if m.height > 0 {
		body = m.renderBodyWithBackground(width, m.bodyHeight(width), body)
	}

	return strings.Join([]string{tabBar, body, hint, status}, "\n")
}

func (m model) renderBodyWithBackground(width, height int, body string) string {
	if width < 1 || height < 1 {
		return body
	}

	contentHeight := lipgloss.Height(body)
	foreground := lipgloss.NewStyle().Width(width).Height(height).Render(body)
	lines := strings.Split(foreground, "\n")
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	if len(lines) > height {
		lines = lines[:height]
	}

	if contentHeight >= height {
		return strings.Join(lines, "\n")
	}

	if ambient := m.renderAmbientBackground(width, height-contentHeight, contentHeight); ambient != "" {
		background := strings.Split(ambient, "\n")
		for i := contentHeight; i < height && i-contentHeight < len(background); i++ {
			lines[i] = background[i-contentHeight]
		}
	}
	return strings.Join(lines, "\n")
}

// bodyHeight is the number of rows left for the body between the tab bar and the
// pinned hint+status chrome. It is shared by View (which fills the region) and
// syncReview (which sizes the Review viewport to it) so the two never disagree.
func (m model) bodyHeight(width int) int {
	used := lipgloss.Height(m.renderTabBar(width)) +
		lipgloss.Height(m.renderHint(width)) +
		lipgloss.Height(m.renderStatusBar(width))
	h := m.height - used
	if h < 1 {
		h = 1
	}
	return h
}

var (
	tabActiveStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("231")).
			Background(lipgloss.Color("63")).
			Padding(0, 1)
	tabInactiveStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("245")).
				Padding(0, 1)
	tabBarStyle = lipgloss.NewStyle().Padding(0, 1)

	bodyStyle         = lipgloss.NewStyle().Padding(1, 2)
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("63"))
	mutedStyle        = colorStyle(render.FieldTone(render.FieldToneCount))
	goalStyle         = colorStyle(render.DepthTone(render.DepthGoal))
	selectedStyle     = styleFromANSI(render.SelectionStyle())
	bucketStyle       = colorStyle(render.DepthTone(render.DepthProject)).Bold(true)
	badgeStyle        = colorStyle(render.FieldTone(render.FieldToneWager))
	pointsEarnedStyle = colorStyle(render.FieldTone(render.FieldTonePoints)).Bold(true)
	promptStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("63"))
	inputStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("231"))
	errorStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	backgroundStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))

	hintStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("244")).
			Padding(0, 2)
	statusBarStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("231")).
			Background(lipgloss.Color("236")).
			Padding(0, 1)
)

func colorStyle(c render.ANSI256) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c))
}

func styleFromANSI(s render.ANSIStyle) lipgloss.Style {
	st := lipgloss.NewStyle()
	if s.Foreground != "" {
		st = st.Foreground(lipgloss.Color(s.Foreground))
	}
	if s.Background != "" {
		st = st.Background(lipgloss.Color(s.Background))
	}
	if s.Bold {
		st = st.Bold(true)
	}
	if s.Faint {
		st = st.Faint(true)
	}
	return st
}

func (m model) renderTabBar(width int) string {
	// Inside a Goal the nested per-goal strip is the visible chrome in place of the
	// top-level tabs (ADR-0012); both render identically so the chrome height is
	// stable whichever is shown.
	if m.inWorkspace() {
		return m.renderWorkspaceTabBar(width)
	}
	labels := make([]string, 0, 3)
	for _, t := range []tab{tabGoals, tabMatrix, tabReview} {
		if t == m.active {
			labels = append(labels, tabActiveStyle.Render(t.label()))
		} else {
			labels = append(labels, tabInactiveStyle.Render(t.label()))
		}
	}
	bar := strings.Join(labels, mutedStyle.Render(" · "))
	return m.renderTabBarLine(bar, width)
}

// renderWorkspaceTabBar draws the nested Overview/Create/Analytics strip with the
// active workspace tab highlighted, shown whenever navigation is inside a Goal
// (Issue 027).
func (m model) renderWorkspaceTabBar(width int) string {
	labels := make([]string, 0, len(workspaceTabs))
	for _, t := range workspaceTabs {
		if t == m.wsTab {
			labels = append(labels, tabActiveStyle.Render(t.label()))
		} else {
			labels = append(labels, tabInactiveStyle.Render(t.label()))
		}
	}
	bar := strings.Join(labels, mutedStyle.Render(" · "))
	return m.renderTabBarLine(bar, width)
}

func (m model) renderTabBarLine(left string, width int) string {
	contentWidth := width - tabBarStyle.GetHorizontalPadding()
	if contentWidth < 1 {
		contentWidth = width
	}
	right := m.renderTabBarRight(contentWidth - lipgloss.Width(left) - 1)
	gap := contentWidth - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return tabBarStyle.Width(width).Render(left + strings.Repeat(" ", gap) + right)
}

func (m model) renderTabBarRight(maxWidth int) string {
	points := pointsEarnedStyle.Render(fmt.Sprintf("%d pts", m.state.PointsEarned))
	quota := m.renderHeaderQuotaMetric(maxWidth - lipgloss.Width(points) - 2)
	if quota == "" {
		return points
	}
	return points + mutedStyle.Render("  ") + quota
}

func (m model) renderHeaderQuotaMetric(maxWidth int) string {
	if m.state == nil || !m.state.DailyQuotaConfig.Enabled || m.state.DailyQuotaConfig.Target < 1 {
		return ""
	}

	config := m.state.DailyQuotaConfig
	progress := m.state.DailyQuotaDay.Progress
	label := mutedStyle.Render(quotaProgressLabel(config.Mode, progress, config.Target))
	percent := quotaProgressPercent(progress, config.Target)

	full := label + mutedStyle.Render(" ") + renderQuotaProgressBarSized(percent, 10, m.state.DailyQuotaDay.Met)
	if lipgloss.Width(full) <= maxWidth {
		return full
	}

	bar := renderQuotaProgressBarSized(percent, 10, m.state.DailyQuotaDay.Met)
	if lipgloss.Width(bar) <= maxWidth {
		return bar
	}

	shortBar := renderQuotaProgressBarSized(percent, 5, m.state.DailyQuotaDay.Met)
	if lipgloss.Width(shortBar) <= maxWidth {
		return shortBar
	}

	return ""
}

func (m model) renderBody() string {
	switch m.active {
	case tabMatrix:
		return bodyStyle.Render(m.renderGlobalMatrixGraph())
	case tabReview:
		// The three-pane report shares the body padding every other tab paints into
		// (Issue 084); each pane's own bordered box handles the framing inside it.
		return bodyStyle.Render(m.renderReviewBody())
	default:
		return bodyStyle.Render(m.renderGoalsTab())
	}
}

// columnWidths returns each column's display width: the widest of its header and
// any cell below it, so a monospace table lines up. Shared by the Goal table and
// the Overview Task table.
func columnWidths(headers []string, rows [][]string) []int {
	widths := make([]int, len(headers))
	for j, h := range headers {
		widths[j] = lipgloss.Width(h)
	}
	for _, r := range rows {
		for j, c := range r {
			if w := lipgloss.Width(c); w > widths[j] {
				widths[j] = w
			}
		}
	}
	return widths
}

// joinCells left-aligns each cell within its column width and joins them with a
// two-space gutter, so the Goal table lines up in the monospace grid. Trailing
// padding on the final column is trimmed to avoid stray spaces.
func joinCells(cells []string, widths []int) string {
	parts := make([]string, len(cells))
	for j, c := range cells {
		pad := widths[j] - lipgloss.Width(c)
		if pad < 0 {
			pad = 0
		}
		parts[j] = c + strings.Repeat(" ", pad)
	}
	return strings.TrimRight(strings.Join(parts, "  "), " ")
}

func (m model) innerBodyHeight() int {
	if m.height <= 0 {
		return 24 - lipgloss.Height(m.renderTabBar(80)) -
			lipgloss.Height(m.renderHint(80)) -
			lipgloss.Height(m.renderStatusBar(80)) -
			bodyStyle.GetVerticalPadding()
	}
	h := m.bodyHeight(m.width) - bodyStyle.GetVerticalPadding()
	if h < 1 {
		return 1
	}
	return h
}

func (m model) innerBodyWidth() int {
	width := m.width
	if width < 1 {
		width = 80
	}
	inner := width - bodyStyle.GetHorizontalPadding()
	if inner < 1 {
		return 1
	}
	return inner
}

func maxLineWidth(lines []string) int {
	width := 0
	for _, line := range lines {
		if w := lipgloss.Width(line); w > width {
			width = w
		}
	}
	return width
}

// truncate shortens a display string to at most n runes, marking elision with an
// ellipsis so a long Task title cannot blow out the Create sidebar's narrow column.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func (m model) dailyLoadWarningMessage(goalID int, deadline time.Time) string {
	load := m.state.DailyLoad(goalID, deadline)
	if load < domain.DailyLoadSoftLimit {
		return ""
	}
	goal := fmt.Sprintf("#%d", goalID)
	if g, ok := m.findGoal(goalID); ok {
		goal = g.Title
	}
	return fmt.Sprintf("Warning: Daily Load for %s under Goal %q is overloaded (%d open tasks already).",
		deadline.Format(render.DateLayout), goal, load)
}

// inputField renders a labelled single-line capture with a block cursor.
func (m model) inputField(label string) string {
	return inputFieldValue(label, m.input)
}

// inputFieldValue renders a labelled single-line capture of an arbitrary buffer
// with a block cursor, shared by the Goal captures and Create text steps.
func inputFieldValue(label, value string) string {
	return promptStyle.Render(label) + inputStyle.Render(value) + "▌"
}

// findGoal returns the Goal with the given id from the live State.
func (m model) findGoal(id int) (domain.Goal, bool) {
	for _, g := range m.state.ListGoals() {
		if g.ID == id {
			return g, true
		}
	}
	return domain.Goal{}, false
}

// numbered renders a "#id  title" line the way the CLI list does, kept here so
// the Goals tab matches the established console shorthand.
func numbered(id int, title string) string {
	return mutedStyle.Render("#"+strconv.Itoa(id)) + "  " + title
}

// renderStatusBar is the persistent bottom bar on every screen (ADR-0006): the
// single active Task with its live HH:MM:SS stopwatch (or `idle` when nothing
// runs — ADR-0007), the Points balance, and a save indicator. The stopwatch is
// recomputed from the live State on every repaint; the once-a-second tick that
// drives those repaints performs no save.
func (m model) renderStatusBar(width int) string {
	timer := "⏱ idle"
	if t, ok := m.runningTask(); ok {
		timer = "▶ " + t.Title + "  " + render.Stopwatch(t.Elapsed(m.clock.Now()))
	}
	left := timer + "   " + render.Balance(m.state.Balance)
	saved := "saved ✓"

	// Right-align the save indicator across the remaining width (2 cols of
	// horizontal padding are reserved by statusBarStyle).
	gap := width - lipgloss.Width(left) - lipgloss.Width(saved) - 2
	if gap < 1 {
		gap = 1
	}
	content := left + strings.Repeat(" ", gap) + saved
	return statusBarStyle.Width(width).Render(content)
}
