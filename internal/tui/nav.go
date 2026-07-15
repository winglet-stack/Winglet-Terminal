package tui

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

//go:embed assets/logo.txt
var goalCoverArt string

//go:embed assets/logo_colors.txt
var goalLogoColorData string

const (
	minSquareSide          = 12
	minQuotaHubPaneWidth   = 18
	goalLogoArtCols        = 44
	goalLogoColorSide      = 24
	goalLogoEmblemColStart = (goalLogoArtCols - goalLogoColorSide) / 2
	// showGoalLogoPane gates viewport display; renderer/assets stay wired for re-enable.
	showGoalLogoPane = false
)

var (
	goalLogoColorsOnce sync.Once
	goalLogoColors     [goalLogoColorSide][goalLogoColorSide]string
)

func parsedGoalLogoColors() [goalLogoColorSide][goalLogoColorSide]string {
	goalLogoColorsOnce.Do(func() {
		for y, line := range strings.Split(strings.TrimSpace(goalLogoColorData), "\n") {
			if y >= goalLogoColorSide {
				break
			}
			fields := strings.Fields(line)
			for x, hex := range fields {
				if x >= goalLogoColorSide {
					break
				}
				goalLogoColors[y][x] = hex
			}
		}
	})
	return goalLogoColors
}

func renderGoalLogoGlyph(ch rune, hex string) string {
	color := lipgloss.Color("#" + hex)
	if ch == ' ' {
		return lipgloss.NewStyle().Background(color).Render(" ")
	}
	return lipgloss.NewStyle().Foreground(color).Render(string(ch))
}

// updateNav handles navigation when no text capture is active: quit, tab
// switching, Esc-to-pop, and (on the Goal list) selection, drill-in, and `n`.
func (m model) updateNav(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		// Capped save through the injected seam, then quit. Holding the error lets
		// Run return it so a failed final save is not swallowed.
		m.saveErr = m.save()
		return m, tea.Quit

	case "esc":
		if m.active == tabGoals && len(m.stack) == 0 && m.quotaMenu != nil {
			return m.updateQuotaMenu(msg)
		}
		if m.active == tabReview && len(m.stack) == 0 && m.reviewMode == reviewModeTrends && m.reviewTrendsSettingsOpen {
			return m.updateReviewTrends(msg)
		}
		// Pop a drill-in frame when there is one — this is also how Esc pops a Goal
		// workspace back to the Goals home table; otherwise leave the read-only
		// Review report back to the Goals spine. A no-op at any other tab root.
		if m.inWorkspaceRoot() && m.wsTab == wsOverview && m.collapseSelectedTaskStateEditor(m.stack[len(m.stack)-1].goalID) {
			return m, nil
		} else if m.inWorkspaceRoot() && m.wsTab == wsOverview && m.collapseSelectedTaskInspector(m.stack[len(m.stack)-1].goalID) {
			return m, nil
		} else if m.inWorkspaceRoot() && m.wsTab == wsBoard && m.collapseBoardFlyout() {
			// On the Board, Esc first collapses an armed transition fly-out (and any
			// reject confirm) before it pops the tab, mirroring the Overview switch.
			return m, nil
		} else if len(m.stack) > 0 {
			m.stack = m.stack[:len(m.stack)-1]
		} else if m.active == tabReview {
			m.switchTab(tabGoals)
		}
		return m, nil
	}

	// Inside a Goal workspace the nested Overview/Create/Analytics strip is the
	// visible chrome (ADR-0012), so the tab-switch vocabulary drives that strip
	// instead of the top-level tabs.
	if m.inWorkspaceRoot() {
		goalID := m.stack[len(m.stack)-1].goalID
		if m.wsTab == wsOverview {
			switch msg.String() {
			case "right", "l", "left", "h":
				if row, ok := m.selectedTaskStateRow(goalID); ok && m.isTaskStateEditorExpanded(row.task.ID) {
					return m.updateWorkspace(goalID, msg)
				}
			}
		}
		// On the Board, ←/→/h/l drive the column cursor and must be captured before
		// the tab-cycle below consumes them (mirror of the wsOverview armed-switch
		// precedence above, and Issue-058's armed-switch key precedence). Tab/Shift+Tab
		// still fall through to the cycle; `[`/`]` and ↑/↓ reach updateBoard at the end.
		if m.wsTab == wsBoard {
			switch msg.String() {
			case "right", "l", "left", "h":
				return m.updateWorkspace(goalID, msg)
			}
		}
		switch msg.String() {
		case "1":
			m.setWorkspaceTab(wsOverview, goalID)
			return m, nil
		case "2":
			m.setWorkspaceTab(wsCreate, goalID)
			return m, nil
		case "3":
			m.setWorkspaceTab(wsBoard, goalID)
			return m, nil
		case "4":
			m.setWorkspaceTab(wsAnalytics, goalID)
			return m, nil
		case "tab", "right", "l":
			m.cycleWorkspaceTab(1, goalID)
			return m, nil
		case "shift+tab", "left", "h":
			m.cycleWorkspaceTab(-1, goalID)
			return m, nil
		}
		return m.updateWorkspace(goalID, msg)
	}

	// The Review tab is dual-mode from Issue 088 (ADR-0026): `t` toggles the Lists
	// report and the Trends chart board from either mode. While Trends is active it
	// owns every key except the top-level tab vocabulary, so the Lists pane keys
	// (Tab focus cycle, h/l, j/k scroll) can never reach the pane state frozen
	// underneath the chart; 1/2/3 and Tab/Shift+Tab fall through and keep switching
	// top-level tabs.
	if m.active == tabReview && len(m.stack) == 0 {
		if msg.String() == "t" {
			return m, m.toggleReviewMode()
		}
		if m.reviewMode == reviewModeTrends {
			switch msg.String() {
			case "1", "2", "3", "tab", "shift+tab":
				// The top-level tab vocabulary passes through below.
			default:
				return m.updateReviewTrends(msg)
			}
		}
	}

	// The Review Lists mode is a three-pane focused-scroll report (Issue 084). It
	// owns focus movement (Tab/Shift+Tab + h/l/←/→, wrapping in reading order) and
	// per-pane scroll (j/k/↑/↓ + page keys), so those keys never leak into top-level
	// tab switching — mirroring the wsBoard/wsOverview key-precedence above. Only the
	// numeric 1/2/3 keys fall through to the tab vocabulary below; quit/esc are
	// already handled at the top.
	if m.active == tabReview && len(m.stack) == 0 && m.reviewMode == reviewModeLists {
		switch msg.String() {
		case "tab", "right", "l":
			m.reviewFocus = (m.reviewFocus + 1) % reviewPaneCount
			return m, nil
		case "shift+tab", "left", "h":
			m.reviewFocus = (m.reviewFocus + reviewPaneCount - 1) % reviewPaneCount
			return m, nil
		case "1", "2", "3":
			// Top-level tab switching stays on the numeric keys (handled just below).
		default:
			var cmd tea.Cmd
			m.reviewPanes[m.reviewFocus], cmd = m.reviewPanes[m.reviewFocus].Update(msg)
			return m, cmd
		}
	}

	// The top-level tab vocabulary applies only at a tab root (not drilled in).
	if len(m.stack) == 0 {
		switch msg.String() {
		case "1":
			m.switchTab(tabGoals)
			return m, nil
		case "2":
			m.switchTab(tabMatrix)
			return m, nil
		case "3":
			m.switchTab(tabReview)
			return m, nil
		case "tab", "right", "l":
			if m.active == tabGoals {
				if msg.String() != "tab" {
					break
				}
			}
			m.switchTab((m.active + 1) % 3)
			return m, nil
		case "shift+tab", "left", "h":
			if m.active == tabGoals {
				if msg.String() != "shift+tab" {
					break
				}
			}
			m.switchTab((m.active + 2) % 3)
			return m, nil
		}
	}

	// Goal-list keys apply only at the Goals tab root (not drilled in, not on
	// Matrix/Review).
	if m.active == tabGoals && len(m.stack) == 0 {
		return m.updateGoalList(msg)
	}
	return m, nil
}

// inWorkspaceRoot reports whether the top drill-in frame is a Goal workspace.
// The nested tab strip and Overview actions are live only here.
func (m model) inWorkspaceRoot() bool {
	if m.active != tabGoals || len(m.stack) == 0 {
		return false
	}
	return true
}

// inWorkspace reports whether navigation is anywhere inside a Goal — the
// workspace surface or a Task detail drilled in above it — so the nested per-goal
// strip is the visible chrome rather than the top-level tabs (ADR-0012).
func (m model) inWorkspace() bool {
	return m.active == tabGoals && len(m.stack) > 0
}

// updateGoalList moves the selection, opens the new-Goal capture, or drills into
// the selected Goal's screen.
func (m model) updateGoalList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.quotaMenu != nil {
		return m.updateQuotaMenu(msg)
	}
	goals := m.state.ListGoals()
	switch msg.String() {
	case "right", "l":
		m.goalHomeFocus = goalHomeFocusQuota
		return m, nil
	case "left", "h":
		m.goalHomeFocus = goalHomeFocusList
		return m, nil
	case "m":
		if m.goalHomeFocus == goalHomeFocusQuota {
			m.openQuotaMenu()
			return m, nil
		}
	case "up", "k":
		if m.goalHomeFocus != goalHomeFocusList {
			return m, nil
		}
		if m.selected > 0 {
			m.selected--
		}
	case "down", "j":
		if m.goalHomeFocus != goalHomeFocusList {
			return m, nil
		}
		if m.selected < len(goals)-1 {
			m.selected++
		}
	case "n":
		if m.goalHomeFocus != goalHomeFocusList {
			return m, nil
		}
		m.inputMode = inputNewGoal
		m.input = ""
	case "enter":
		if m.goalHomeFocus == goalHomeFocusQuota {
			if !m.state.DailyQuotaConfig.Enabled || m.state.DailyQuotaConfig.Target < 1 {
				m.openQuotaMenu()
			}
			return m, nil
		}
		if m.goalHomeFocus != goalHomeFocusList {
			return m, nil
		}
		if len(goals) > 0 {
			m.clampSelected(len(goals))
			m.taskSel = 0
			m.wsTab = wsOverview // each Goal opens on its Overview surface (ADR-0012)
			m.create = nil       // a fresh Create flow per Goal entry (Issue 028)
			m.expandGeneralProject(goals[m.selected].ID)
			m.stack = append(m.stack, frame{goalID: goals[m.selected].ID})
		}
	}
	return m, nil
}

// renderGoalsTab routes the Goals spine to onboarding, a drilled-in Goal screen,
// or the Goal list, in that precedence (ADR-0008).
func (m model) renderGoalsTab() string {
	if m.wager != nil {
		return m.renderWager()
	}
	if m.inputMode == inputOnboard {
		return m.renderOnboarding()
	}
	if len(m.stack) > 0 {
		top := m.stack[len(m.stack)-1]
		return m.renderWorkspace(top.goalID)
	}
	return m.renderGoalList()
}

// renderOnboarding is the first-run screen: a welcome plus the first-Goal capture
// (Requirements §9; ADR-0008). It cannot be skipped until a Goal exists.
func (m model) renderOnboarding() string {
	left := titleStyle.Render("Welcome to Winglet Terminal") + "\n\n" +
		mutedStyle.Render("Every Task ladders up to a Goal. Name your first Goal to begin.") +
		"\n\n" + m.inputField("Goal: ")
	return strings.TrimRight(m.renderGoalHomeSplit(left), "\n")
}

// renderGoalList lists the Goals in their stable order with a selection cursor,
// and shows the new-Goal capture when `n` is active (ADR-0008).
func (m model) renderGoalList() string {
	goals := m.state.ListGoals()

	sel := m.selected
	if sel >= len(goals) {
		sel = len(goals) - 1
	}
	var left strings.Builder
	left.WriteString(titleStyle.Render("Goals"))
	left.WriteString("\n\n")
	if len(goals) > 0 {
		left.WriteString(m.renderGoalTable(goals, sel))
	}

	if m.inputMode == inputNewGoal {
		left.WriteString("\n")
		left.WriteString(m.inputField("New goal: "))
	}
	return strings.TrimRight(m.renderGoalHomeSplit(left.String()), "\n")
}

func (m model) renderGoalHomeSplit(left string) string {
	left = strings.TrimRight(left, "\n")
	if left == "" {
		return ""
	}
	innerWidth := m.innerBodyWidth()
	leftW, rightW := goalHomeSplitWidths(innerWidth, goalHomePaneWidth(left))
	var rightPane string
	if m.inputMode != inputOnboard {
		if !goalHomeCanUseSidePane(rightW, m.innerBodyHeight()) {
			fullLeft := lipgloss.NewStyle().Width(innerWidth).Render(left)
			return strings.TrimRight(fullLeft, "\n") + "\n\n" + m.renderQuotaHub(innerWidth)
		}
		rightPane = m.renderQuotaHub(rightW)
	} else if showGoalLogoPane {
		rightPane = renderGoalLogoPane(rightW, m.innerBodyHeight())
	}
	if rightPane == "" {
		return lipgloss.NewStyle().Width(innerWidth).Render(left)
	}
	leftPane := lipgloss.NewStyle().Width(leftW).Render(left)
	return lipgloss.JoinHorizontal(
		lipgloss.Top,
		leftPane,
		strings.Repeat(" ", createColumnGutterWidth),
		rightPane,
	)
}

func goalHomeCanUseSidePane(width, bodyHeight int) bool {
	if width < minQuotaHubPaneWidth {
		return false
	}
	return minInts(width, bodyHeight) >= minSquareSide
}

func (m model) renderQuotaHub(width int) string {
	if width < 1 || m.state == nil {
		return ""
	}
	m.state.EnsureQuotaDay(m.clock.Now())

	indicator := "  "
	if m.goalHomeFocus == goalHomeFocusQuota {
		indicator = "> "
	}
	title := titleStyle.Render(indicator + "Daily Quota")
	lines := []string{title}
	if m.quotaNotice != "" {
		lines = append(lines, errorStyle.Render(m.quotaNotice))
	}
	if m.quotaMenu != nil {
		lines = append(lines, m.renderQuotaMenu())
		return lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
	}

	config := m.state.DailyQuotaConfig
	if !config.Enabled || config.Target < 1 {
		lines = append(lines, mutedStyle.Render("press m to configure"))
		return lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
	}

	progress := m.state.DailyQuotaDay.Progress
	label := quotaProgressLabel(config.Mode, progress, config.Target)
	percent := quotaProgressPercent(progress, config.Target)
	lines = append(lines,
		mutedStyle.Render(label),
		renderQuotaProgressBar(percent, m.state.DailyQuotaDay.Met),
	)
	if m.state.DailyQuotaDay.Met {
		lines = append(lines, pointsEarnedStyle.Render("2x active"))
	}
	return lipgloss.NewStyle().Width(width).Render(strings.Join(lines, "\n"))
}

func quotaProgressLabel(mode domain.QuotaMode, progress, target int) string {
	switch mode {
	case domain.QuotaModeTaskCount:
		return fmt.Sprintf("%d/%d tasks", progress, target)
	default:
		return fmt.Sprintf("%d/%d pts", progress, target)
	}
}

func quotaProgressPercent(progress, target int) int {
	if target < 1 {
		return 0
	}
	return (progress*100 + target/2) / target
}

func renderQuotaProgressBar(percent int, met bool) string {
	return renderQuotaProgressBarSized(percent, 10, met)
}

func renderQuotaProgressBarSized(percent, width int, met bool) string {
	filled, track, suffix := quotaProgressBarSegments(percent, width)
	fillTone := render.TaskStatusStyle(domain.LifecycleDone).Foreground
	if met {
		fillTone = render.FieldTone(render.FieldTonePoints)
	}
	return colorStyle(fillTone).Render(filled) +
		colorStyle(render.ProgressBarTrackTone()).Render(track) +
		colorStyle(render.FieldTone(render.FieldToneCount)).Render(suffix)
}

func quotaProgressBarSegments(percent, width int) (filled, track, suffix string) {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	if width < 1 {
		width = 1
	}
	filledCells := (percent*width + 50) / 100
	if filledCells > width {
		filledCells = width
	}
	return strings.Repeat("█", filledCells),
		strings.Repeat("░", width-filledCells),
		fmt.Sprintf(" %3d%%", percent)
}

func goalHomeSplitWidths(innerWidth, leftWidth int) (int, int) {
	if innerWidth < 1 {
		innerWidth = 1
	}
	if leftWidth < 1 {
		leftWidth = 1
	}
	rightWidth := innerWidth - leftWidth - createColumnGutterWidth
	if rightWidth < 0 {
		rightWidth = 0
	}
	return leftWidth, rightWidth
}

func goalHomePaneWidth(rendered string) int {
	lines := strings.Split(strings.TrimRight(rendered, "\n"), "\n")
	if len(lines) == 0 {
		return 1
	}
	width := maxLineWidth(lines)
	if width < 1 {
		return 1
	}
	return width
}

func renderGoalLogoPane(width, bodyHeight int) string {
	if width < 1 || bodyHeight < 1 {
		return ""
	}
	lines := goalLogoArtLines()
	if len(lines) == 0 {
		return ""
	}
	artWidth := maxLineWidth(lines)
	side := minInts(width, bodyHeight, len(lines), artWidth)
	if side < minSquareSide {
		return ""
	}

	rowStart := 0
	if len(lines) > side {
		rowStart = (len(lines) - side) / 2
	}
	colStart := 0
	if artWidth > side {
		colStart = (artWidth - side) / 2
	}

	colors := parsedGoalLogoColors()
	rendered := make([]string, side)
	for cr := 0; cr < side; cr++ {
		artRow := rowStart + cr
		line := lines[artRow]
		var b strings.Builder
		for cc := 0; cc < side; cc++ {
			artCol := colStart + cc
			ch := rune(' ')
			if artCol < len(line) {
				ch = rune(line[artCol])
			}
			pngRow := artRow
			pngCol := artCol - goalLogoEmblemColStart
			hex := colors[pngRow][pngCol]
			b.WriteString(renderGoalLogoGlyph(ch, hex))
		}
		rendered[cr] = b.String()
	}

	leftPad := (width - side) / 2
	rightPad := width - side - leftPad
	for i, line := range rendered {
		if lineW := lipgloss.Width(line); lineW < side {
			line = line + strings.Repeat(" ", side-lineW)
		}
		rendered[i] = strings.Repeat(" ", leftPad) + line + strings.Repeat(" ", rightPad)
	}
	return strings.Join(rendered, "\n")
}

func goalLogoArtLines() []string {
	art := strings.ReplaceAll(goalCoverArt, "\r\n", "\n")
	art = strings.ReplaceAll(art, "\r", "\n")
	if art == "" {
		return nil
	}
	lines := strings.Split(strings.TrimRight(art, "\n"), "\n")
	return lines
}

// renderGoalTable draws the Home Goal table with the universal leading-name /
// trailing-metrics shape (Issue 033). The helper stays left-aligned so the Home
// Goal list and later Project/Task tables share the same leading-indent shape.
func (m model) renderGoalTable(goals []domain.Goal, sel int) string {
	categoryHues := m.categoryHues()
	rows := make([]goalTableRow, len(goals))
	plainRows := make([]goalTableRow, len(goals))
	for i, g := range goals {
		categories := m.goalCategories(g.ID)
		rows[i] = goalTableRow{
			name:       colorStyle(render.IdentityHue(i)).Render(g.Title),
			count:      colorStyle(render.FieldTone(render.FieldToneCount)).Render(strconv.Itoa(m.state.GoalTaskCount(g.ID))),
			created:    colorStyle(render.FieldTone(render.FieldToneCount)).Render(render.GoalDate(g.CreatedAt)),
			progress:   colorStyle(render.FieldTone(render.FieldToneCount)).Render(render.Percent(m.state.GoalCompletionPercent(g.ID))),
			categories: m.renderCategoryChips(categories, categoryHues),
		}
		plainRows[i] = goalTableRow{
			name:       g.Title,
			count:      strconv.Itoa(m.state.GoalTaskCount(g.ID)),
			created:    render.GoalDate(g.CreatedAt),
			progress:   render.Percent(m.state.GoalCompletionPercent(g.ID)),
			categories: renderPlainCategoryChips(categories),
		}
	}

	header := goalTableRow{
		name:       mutedStyle.Render("Name"),
		count:      mutedStyle.Render("Task Count"),
		created:    mutedStyle.Render("Date Created"),
		progress:   mutedStyle.Render("Progress"),
		categories: mutedStyle.Render("Categories"),
	}

	widths := goalMetricWidths(header, rows)
	headerCluster := renderGoalMetricCluster(header, widths, true)
	tableWidth := lipgloss.Width(header.name) + 4 + lipgloss.Width(headerCluster)
	for _, r := range rows {
		cluster := renderGoalMetricCluster(r, widths, false)
		w := lipgloss.Width(r.name) + 4 + lipgloss.Width(cluster)
		if w > tableWidth {
			tableWidth = w
		}
	}

	var b strings.Builder
	b.WriteString("  ")
	b.WriteString(renderGoalLeadingClusterLine(header.name, headerCluster, tableWidth))
	b.WriteString("\n")
	for i, r := range rows {
		cluster := renderGoalMetricCluster(r, widths, false)
		line := renderGoalLeadingClusterLine(r.name, cluster, tableWidth)
		if i == sel && m.inputMode == inputNone && m.goalHomeFocus == goalHomeFocusList {
			plain := plainRows[i]
			plainCluster := renderPlainGoalMetricCluster(plain, widths, false)
			plainLine := renderGoalLeadingClusterLine(plain.name, plainCluster, tableWidth)
			b.WriteString(selectedStyle.Render("> " + plainLine))
		} else {
			b.WriteString("  ")
			b.WriteString(line)
		}
		b.WriteString("\n")
	}
	return b.String()
}

type goalTableRow struct {
	name       string
	count      string
	created    string
	progress   string
	categories string
}

func goalMetricWidths(header goalTableRow, rows []goalTableRow) [3]int {
	widths := [3]int{
		lipgloss.Width(header.count),
		lipgloss.Width(header.created),
		lipgloss.Width(header.progress),
	}
	for _, r := range rows {
		cells := []string{r.count, r.created, r.progress}
		for i, c := range cells {
			if w := lipgloss.Width(c); w > widths[i] {
				widths[i] = w
			}
		}
	}
	return widths
}

func renderGoalMetricCluster(r goalTableRow, widths [3]int, includeCategories bool) string {
	return renderGoalMetricClusterWithSeparator(r, widths, includeCategories, mutedStyle.Render(" · "))
}

func renderPlainGoalMetricCluster(r goalTableRow, widths [3]int, includeCategories bool) string {
	return renderGoalMetricClusterWithSeparator(r, widths, includeCategories, " · ")
}

func renderGoalMetricClusterWithSeparator(r goalTableRow, widths [3]int, includeCategories bool, separator string) string {
	cells := []string{
		padLeft(r.count, widths[0]),
		padLeft(r.created, widths[1]),
		padLeft(r.progress, widths[2]),
	}
	if includeCategories || r.categories != "" {
		cells = append(cells, r.categories)
	}
	return strings.Join(cells, separator)
}

func renderGoalLeadingClusterLine(name, cluster string, width int) string {
	gap := width - lipgloss.Width(name) - lipgloss.Width(cluster)
	if gap < 4 {
		gap = 4
	}
	return name + strings.Repeat(" ", gap) + cluster
}

func padLeft(s string, width int) string {
	pad := width - lipgloss.Width(s)
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + s
}

func (m model) goalCategories(goalID int) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range m.state.ListProjects(goalID) {
		category := strings.TrimSpace(p.Category)
		if category == "" || seen[category] {
			continue
		}
		seen[category] = true
		out = append(out, category)
	}
	return out
}

func (m model) categoryHues() map[string]render.ANSI256 {
	hues := map[string]render.ANSI256{}
	next := 0
	for _, p := range m.state.Projects {
		category := strings.TrimSpace(p.Category)
		if category == "" {
			continue
		}
		if _, ok := hues[category]; ok {
			continue
		}
		hues[category] = render.IdentityHue(next)
		next++
	}
	return hues
}

func (m model) renderCategoryChips(categories []string, hues map[string]render.ANSI256) string {
	chips := make([]string, 0, len(categories))
	for _, category := range categories {
		hue, ok := hues[category]
		if !ok {
			hue = render.IdentityHue(len(hues))
		}
		chips = append(chips, colorStyle(hue).Render("["+category+"]"))
	}
	return strings.Join(chips, " ")
}

func renderPlainCategoryChips(categories []string) string {
	chips := make([]string, 0, len(categories))
	for _, category := range categories {
		chips = append(chips, "["+category+"]")
	}
	return strings.Join(chips, " ")
}

func cropLinesToWidth(lines []string, width int) []string {
	if width < 1 {
		return nil
	}
	cropped := make([]string, len(lines))
	for i, line := range lines {
		if lipgloss.Width(line) <= width {
			cropped[i] = line
			continue
		}
		runes := []rune(line)
		if len(runes) <= width {
			cropped[i] = line
			continue
		}
		start := (len(runes) - width) / 2
		cropped[i] = string(runes[start : start+width])
	}
	return cropped
}

func minInts(first int, rest ...int) int {
	minimum := first
	for _, n := range rest {
		if n < minimum {
			minimum = n
		}
	}
	return minimum
}
