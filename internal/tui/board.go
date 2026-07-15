package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
)

// boardColumns is the fixed left-to-right order of the Task Board's four columns.
// BoardNone (Abandoned) is deliberately absent — those Tasks appear in no column.
var boardColumns = []domain.BoardColumn{
	domain.BoardToDo,
	domain.BoardInProgress,
	domain.BoardInReview,
	domain.BoardDone,
}

// boardColumnCount is the fixed number of board columns; the cursor's per-column
// row memory (model.boardRowMem) is sized from it. It must stay in step with
// len(boardColumns) — a package init guards that so the two cannot drift.
const boardColumnCount = 4

func init() {
	if len(boardColumns) != boardColumnCount {
		panic("boardColumnCount out of sync with boardColumns")
	}
}

const (
	// boardSeparatorWidth is the display width of the tinted rule between two
	// columns: a space, the `│` glyph, and a space, so the columns have equal
	// margins around a continuous vertical line.
	boardSeparatorWidth = 3
	// minBoardColWidth is the narrowest a column may get before the four-column
	// layout degrades to a stacked fallback rather than crushing cards illegibly.
	minBoardColWidth = 10
)

// boardColumnName is the header label for a Task Board column.
func boardColumnName(col domain.BoardColumn) string {
	switch col {
	case domain.BoardToDo:
		return "To-Do"
	case domain.BoardInProgress:
		return "In-Progress"
	case domain.BoardInReview:
		return "In-Review"
	case domain.BoardDone:
		return "Done"
	default:
		return ""
	}
}

// boardTransition is one legal move on the Task Board's flip-out switch (Issue
// 082). The four values map one-to-one onto the 079 domain methods.
type boardTransition int

const (
	boardTransitionStart  boardTransition = iota // To-Do → In-Progress (StartTask)
	boardTransitionReview                        // In-Progress → In-Review (EnterReview)
	boardTransitionFinish                        // In-Review → Done, accept (FinishTask)
	boardTransitionReject                        // In-Review → To-Do, reject (RejectReview)
)

// boardColumnTransitions is the ordered set of chips a card in the given column
// flips out. Forward chips come first in destination order; In-Review's destructive
// reject chip comes last (mirroring the Overview switch's Abandon), and Done is
// terminal with no transition.
func boardColumnTransitions(col domain.BoardColumn) []boardTransition {
	switch col {
	case domain.BoardToDo:
		return []boardTransition{boardTransitionStart}
	case domain.BoardInProgress:
		return []boardTransition{boardTransitionReview}
	case domain.BoardInReview:
		return []boardTransition{boardTransitionFinish, boardTransitionReject}
	default:
		return nil
	}
}

// boardTransitionLabel is the chip text — the destination board column's name (the
// column and tint already carry the board position, ADR-0024).
func boardTransitionLabel(tr boardTransition) string {
	switch tr {
	case boardTransitionStart:
		return "In-Progress"
	case boardTransitionReview:
		return "In-Review"
	case boardTransitionFinish:
		return "Done"
	default: // boardTransitionReject
		return "To-Do"
	}
}

// boardTransitionTone is the chip colour under the ADR-0015 action palette: a
// forward chip takes its destination board-column colour (ADR-0024), while the
// destructive reject chip is red, exactly like the Inspector's Abandon.
func boardTransitionTone(tr boardTransition) render.ANSI256 {
	switch tr {
	case boardTransitionStart:
		return render.BoardColumnTone(domain.BoardInProgress)
	case boardTransitionReview:
		return render.BoardColumnTone(domain.BoardInReview)
	case boardTransitionFinish:
		return render.BoardColumnTone(domain.BoardDone)
	default: // boardTransitionReject — destructive red, independent of To-Do's blue
		return render.SignalTone(5)
	}
}

// updateBoard handles the Board tab's own keys. When disarmed the 2D cursor moves
// (Left/Right skip between columns, Up/Down within one) and `[`/`]` switch Project;
// Enter arms the selected card's inline flip-out transition switch (Issue 082). Once
// armed, keys route through updateBoardArmed so chip traversal/apply take precedence
// over the column cursor. Cursor movement disarms any open fly-out.
func (m model) updateBoard(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.boardArmed {
		return m.updateBoardArmed(goalID, msg)
	}
	switch msg.String() {
	case "]":
		m.cycleBoardProject(goalID, 1)
		m.resetBoardCursor(goalID)
	case "[":
		m.cycleBoardProject(goalID, -1)
		m.resetBoardCursor(goalID)
	case "up", "k":
		m.boardCursorVertical(goalID, -1)
	case "down", "j":
		m.boardCursorVertical(goalID, 1)
	case "left", "h":
		m.boardCursorHorizontal(goalID, -1)
	case "right", "l":
		m.boardCursorHorizontal(goalID, 1)
	case "enter":
		m.armBoardFlyout(goalID)
	}
	return m, nil
}

// updateBoardArmed drives the flipped-out transition switch. Left/Right (h/l)
// traverse the chips with wrap (only In-Review has more than one), Up/Down or Esc
// disarm without applying, and Enter applies the highlighted chip. A destructive
// In-Review reject may first route through the one-step confirm gate below.
func (m model) updateBoardArmed(goalID int, msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.boardRejectConfirm {
		switch msg.String() {
		case "enter":
			return m.applyBoardReject(goalID)
		case "up", "k", "down", "j":
			m.disarmBoardFlyout()
		}
		// Esc is handled by the nav Esc precedence (collapseBoardFlyout); every
		// other key is swallowed so the confirm stays put until answered.
		return m, nil
	}
	chips := m.armedBoardChips(goalID)
	if len(chips) == 0 {
		// The armed card vanished (e.g. re-bucketed underneath us); fall back to a
		// clean disarmed cursor.
		m.disarmBoardFlyout()
		return m, nil
	}
	switch msg.String() {
	case "left", "h":
		m.boardChipSel = (m.boardChipSel - 1 + len(chips)) % len(chips)
	case "right", "l":
		m.boardChipSel = (m.boardChipSel + 1) % len(chips)
	case "up", "k", "down", "j":
		m.disarmBoardFlyout()
	case "enter":
		if m.boardChipSel < 0 || m.boardChipSel >= len(chips) {
			m.boardChipSel = 0
		}
		return m.applyBoardChip(goalID, chips[m.boardChipSel])
	}
	return m, nil
}

// selectedBoardTask returns the Task the 2D cursor rests on, its board column, and
// whether the focused column actually has a card there.
func (m model) selectedBoardTask(goalID int) (domain.Task, domain.BoardColumn, bool) {
	buckets := m.boardColumnBuckets(goalID, m.clock.Now())
	if m.boardCol < 0 || m.boardCol >= len(buckets) {
		return domain.Task{}, domain.BoardNone, false
	}
	col := boardColumns[m.boardCol]
	tasks := buckets[m.boardCol]
	if len(tasks) == 0 {
		return domain.Task{}, col, false
	}
	row := boardClampRow(m.boardRowMem[m.boardCol], len(tasks))
	return tasks[row], col, true
}

// armedBoardChips are the legal transition chips for the currently selected card, or
// nil when nothing is selected or the column is terminal (Done).
func (m model) armedBoardChips(goalID int) []boardTransition {
	_, col, ok := m.selectedBoardTask(goalID)
	if !ok {
		return nil
	}
	return boardColumnTransitions(col)
}

// armBoardFlyout flips out the selected card's transition chips, if it has any. A
// Done card (or an empty column) has no legal transition, so Enter is a no-op there.
func (m *model) armBoardFlyout(goalID int) {
	chips := m.armedBoardChips(goalID)
	if len(chips) == 0 {
		return
	}
	m.boardArmed = true
	m.boardChipSel = 0
	m.boardRejectConfirm = false
}

// disarmBoardFlyout collapses the fly-out (and any confirm gate) back to a plain
// selected card.
func (m *model) disarmBoardFlyout() {
	m.boardArmed = false
	m.boardChipSel = 0
	m.boardRejectConfirm = false
}

// collapseBoardFlyout is the Board's Esc precedence: it cancels an open reject
// confirm first, then collapses the fly-out, reporting whether it consumed the Esc
// so the caller only pops the Board tab once nothing is armed.
func (m *model) collapseBoardFlyout() bool {
	if m.boardRejectConfirm {
		m.boardRejectConfirm = false
		return true
	}
	if m.boardArmed {
		m.disarmBoardFlyout()
		return true
	}
	return false
}

// applyBoardChip runs the domain transition behind a highlighted chip, then re-seats
// the cursor. Start replicates the ADR-0018 Time-wager start gate; Reject may open a
// proportional confirm before it forfeits anything.
func (m model) applyBoardChip(goalID int, chip boardTransition) (tea.Model, tea.Cmd) {
	task, _, ok := m.selectedBoardTask(goalID)
	if !ok {
		m.disarmBoardFlyout()
		return m, nil
	}
	switch chip {
	case boardTransitionStart:
		return m.applyBoardStart(goalID, task)
	case boardTransitionReview:
		return m.applyBoardSimple(goalID, m.state.EnterReview(task.ID, m.clock))
	case boardTransitionFinish:
		return m.applyBoardSimple(goalID, m.state.FinishTask(task.ID, m.clock))
	case boardTransitionReject:
		return m.applyBoardRejectRequest(goalID, task)
	}
	m.disarmBoardFlyout()
	return m, nil
}

// applyBoardStart mirrors the Inspector's ADR-0018 gate before starting a
// Time-wagered Task from the board: if another Time-wagered Task holds the single
// active slot, refuse with a transient notice and leave the fly-out disarmed.
func (m model) applyBoardStart(goalID int, task domain.Task) (tea.Model, tea.Cmd) {
	m.disarmBoardFlyout()
	if taskHasActiveTimeWager(task) {
		if _, occupied := m.state.InProgressTimeWagerTask(task.ID); occupied {
			m.notice = timeWagerBlockedNotice
			m.noticeGoalID = goalID
			return m, nil
		}
	}
	if err := m.state.StartTask(task.ID, m.clock); err != nil {
		return m, nil
	}
	m.notice = ""
	m.noticeGoalID = 0
	m.saveErr = m.save()
	m.reseatBoardAfterApply(goalID)
	return m, m.armTicker()
}

// applyBoardSimple applies a transition whose domain call was already made,
// autosaving and re-seating the cursor on success and always disarming.
func (m model) applyBoardSimple(goalID int, err error) (tea.Model, tea.Cmd) {
	m.disarmBoardFlyout()
	if err != nil {
		return m, nil
	}
	m.saveErr = m.save()
	m.reseatBoardAfterApply(goalID)
	return m, nil
}

// applyBoardRejectRequest handles the destructive In-Review → To-Do reject. When
// nothing is at stake (no active wager and zero Elapsed) it rejects immediately;
// otherwise it arms a one-step confirm showing what the reset forfeits (ADR-0023).
func (m model) applyBoardRejectRequest(goalID int, task domain.Task) (tea.Model, tea.Cmd) {
	if boardRejectAtStake(task, m.clock.Now()) {
		m.boardRejectConfirm = true
		return m, nil
	}
	return m.applyBoardReject(goalID)
}

// applyBoardReject performs the reject: it forfeits any active wager, wipes Elapsed,
// and returns the Task to To-Do, then autosaves and re-seats the cursor.
func (m model) applyBoardReject(goalID int) (tea.Model, tea.Cmd) {
	task, _, ok := m.selectedBoardTask(goalID)
	if !ok {
		m.disarmBoardFlyout()
		return m, nil
	}
	err := m.state.RejectReview(task.ID, m.clock)
	m.disarmBoardFlyout()
	if err != nil {
		return m, nil
	}
	m.saveErr = m.save()
	m.reseatBoardAfterApply(goalID)
	return m, nil
}

// reseatBoardAfterApply re-buckets the columns after a transition moved a Task and
// keeps the cursor sensible: it stays in the source column (clamped to its new
// length) unless that column emptied, in which case it hops to the nearest
// non-empty column so the selection never dangles on a gap.
func (m *model) reseatBoardAfterApply(goalID int) {
	buckets := m.boardColumnBuckets(goalID, m.clock.Now())
	if len(buckets[m.boardCol]) == 0 {
		m.boardCol = boardNearestNonEmptyColumn(buckets, m.boardCol)
	}
	m.clampBoardRow(m.boardCol, len(buckets[m.boardCol]))
}

// boardNearestNonEmptyColumn finds the closest non-empty column to `from` (scanning
// left then right at each distance), or `from` itself when the board is empty.
func boardNearestNonEmptyColumn(buckets [][]domain.Task, from int) int {
	for dist := 1; dist < len(buckets); dist++ {
		if left := from - dist; left >= 0 && len(buckets[left]) > 0 {
			return left
		}
		if right := from + dist; right < len(buckets) && len(buckets[right]) > 0 {
			return right
		}
	}
	return from
}

// boardRejectAtStake reports whether an In-Review reject would cost the user
// something — an active Wager forfeited or banked Elapsed Time wiped — so the UI
// knows to demand a confirm rather than rejecting silently.
func boardRejectAtStake(t domain.Task, now time.Time) bool {
	if t.Wager != nil && t.Wager.IsActive() {
		return true
	}
	return t.Elapsed(now) > 0
}

// boardColumnBuckets buckets the selected Project's Tasks into the four board
// columns (BoardNone/Abandoned dropped) and sorts each for display, so the cursor
// logic and the renderer agree on column membership and row order.
func (m model) boardColumnBuckets(goalID int, now time.Time) [][]domain.Task {
	projects := m.state.ListProjects(goalID)
	var tasks []domain.Task
	if len(projects) > 0 {
		idx := boardProjectIndex(projects, m.boardProjectID)
		tasks = m.boardProjectTasks(projects[idx].ID)
	}
	buckets := make([][]domain.Task, len(boardColumns))
	for i, col := range boardColumns {
		colTasks := boardBucket(tasks, col)
		sortBoardColumn(col, colTasks, now)
		buckets[i] = colTasks
	}
	return buckets
}

// resetBoardCursor seats the 2D cursor on the first non-empty column (row 0) and
// clears per-column row memory. It runs when the Board is (re-)entered and when the
// `[`/`]` switcher re-scopes the columns to a different Project.
func (m *model) resetBoardCursor(goalID int) {
	m.boardRowMem = [boardColumnCount]int{}
	m.boardCol = firstNonEmptyBoardColumn(m.boardColumnBuckets(goalID, m.clock.Now()))
	m.disarmBoardFlyout()
}

// firstNonEmptyBoardColumn is the index of the leftmost column that has cards, or 0
// when every column is empty (the cursor then rests on an empty To-Do).
func firstNonEmptyBoardColumn(buckets [][]domain.Task) int {
	for i := range buckets {
		if len(buckets[i]) > 0 {
			return i
		}
	}
	return 0
}

// boardCursorVertical moves the cursor up/down within the focused column, clamping
// at the first/last card (no wrap — a kanban feel). An empty focused column has
// nothing to move.
func (m *model) boardCursorVertical(goalID, delta int) {
	buckets := m.boardColumnBuckets(goalID, m.clock.Now())
	n := len(buckets[m.boardCol])
	if n == 0 {
		return
	}
	row := m.boardRowMem[m.boardCol] + delta
	if row < 0 {
		row = 0
	}
	if row > n-1 {
		row = n - 1
	}
	m.boardRowMem[m.boardCol] = row
}

// boardCursorHorizontal moves the cursor to the next non-empty column in the given
// direction, skipping empty columns and stopping at the outermost non-empty column
// (no wrap). The destination's remembered row is clamped to its current length, so
// per-column row memory survives round trips while never pointing past the cards.
func (m *model) boardCursorHorizontal(goalID, delta int) {
	buckets := m.boardColumnBuckets(goalID, m.clock.Now())
	col := m.boardCol
	for {
		col += delta
		if col < 0 || col >= len(boardColumns) {
			return // no non-empty column that way; stay put
		}
		if len(buckets[col]) > 0 {
			break
		}
	}
	m.boardCol = col
	m.clampBoardRow(col, len(buckets[col]))
}

// clampBoardRow keeps a column's remembered row within [0, n-1] (0 when empty).
func (m *model) clampBoardRow(col, n int) {
	switch {
	case n <= 0:
		m.boardRowMem[col] = 0
	case m.boardRowMem[col] > n-1:
		m.boardRowMem[col] = n - 1
	case m.boardRowMem[col] < 0:
		m.boardRowMem[col] = 0
	}
}

// ensureBoardProject points the Board at a valid Project for the given Goal. It
// keeps the current selection while it still belongs to this Goal, otherwise it
// re-defaults to the Goal's General (or first) Project — so re-entering the Board
// on a different Goal lands on General, as the slice allows.
func (m *model) ensureBoardProject(goalID int) {
	projects := m.state.ListProjects(goalID)
	for _, p := range projects {
		if p.ID == m.boardProjectID {
			return
		}
	}
	m.boardProjectID = defaultBoardProjectID(projects)
}

// cycleBoardProject advances the Board's Project selection by delta over the
// Goal's Projects in their listed order, wrapping at both ends.
func (m *model) cycleBoardProject(goalID, delta int) {
	projects := m.state.ListProjects(goalID)
	if len(projects) == 0 {
		m.boardProjectID = 0
		return
	}
	idx := boardProjectIndex(projects, m.boardProjectID)
	n := len(projects)
	idx = (idx%n + delta%n + n) % n
	m.boardProjectID = projects[idx].ID
}

// defaultBoardProjectID is the Goal's General Project (every Goal has one), or its
// first Project if General is somehow absent, or 0 for a Goal with no Projects.
func defaultBoardProjectID(projects []domain.Project) int {
	for _, p := range projects {
		if p.Name == domain.GeneralProjectName {
			return p.ID
		}
	}
	if len(projects) > 0 {
		return projects[0].ID
	}
	return 0
}

// boardProjectIndex is the position of the selected Project in the listed order,
// or 0 (the default General/first slot) when the id is stale or unset.
func boardProjectIndex(projects []domain.Project, id int) int {
	for i, p := range projects {
		if p.ID == id {
			return i
		}
	}
	return 0
}

// renderBoard draws the read-only Task Board: the Goal header, the Project
// switcher, and four equal-width columns (To-Do / In-Progress / In-Review / Done)
// separated by continuous tinted vertical rules, full workspace height.
func (m model) renderBoard(goalID int) string {
	goal, ok := m.findGoal(goalID)
	if !ok {
		return titleStyle.Render("Goal not found")
	}
	now := m.clock.Now()
	width := m.innerBodyWidth()

	header := titleStyle.Render(goal.Title) + "  " + mutedStyle.Render("#"+strconv.Itoa(goal.ID))
	switcher := m.renderBoardSwitcher(goalID)
	headerBlock := header + "\n" + switcher
	if banner := m.boardBanner(goalID, now); banner != "" {
		headerBlock += "\n" + banner
	}

	boardHeight := m.innerBodyHeight() - lipgloss.Height(headerBlock) - 1
	if boardHeight < 2 {
		boardHeight = 2
	}

	body := m.renderBoardColumns(goalID, now, width, boardHeight)
	return strings.TrimRight(headerBlock+"\n\n"+body, "\n")
}

// renderBoardSwitcher shows the current Project name plus its position among the
// Goal's Projects (e.g. `‹ General › (1/3)`). The `[`/`]` keys that drive it are
// advertised on the hint line.
func (m model) renderBoardSwitcher(goalID int) string {
	projects := m.state.ListProjects(goalID)
	if len(projects) == 0 {
		return mutedStyle.Render("No projects")
	}
	idx := boardProjectIndex(projects, m.boardProjectID)
	name := colorStyle(render.DepthTone(render.DepthProject)).Bold(true).Render(projects[idx].Name)
	pos := mutedStyle.Render(fmt.Sprintf(" (%d/%d)", idx+1, len(projects)))
	return mutedStyle.Render("‹ ") + name + mutedStyle.Render(" ›") + pos
}

// boardBanner is the optional line under the switcher: the destructive-reject
// confirm prompt when that gate is armed, otherwise a transient notice (e.g. the
// ADR-0018 Time-wager start block) addressed to this Goal. Empty when neither
// applies.
func (m model) boardBanner(goalID int, now time.Time) string {
	if m.boardRejectConfirm {
		if task, _, ok := m.selectedBoardTask(goalID); ok {
			return errorStyle.Render(boardRejectConfirmText(task, now))
		}
	}
	if m.notice != "" && m.noticeGoalID == goalID {
		return errorStyle.Render(m.notice)
	}
	return ""
}

// boardRejectConfirmText spells out what a reject would cost, composed from the
// live wager/elapsed so the user sees exactly what the reset forfeits (ADR-0023).
func boardRejectConfirmText(t domain.Task, now time.Time) string {
	parts := make([]string, 0, 2)
	if t.Wager != nil && t.Wager.IsActive() {
		parts = append(parts, "forfeits wager")
	}
	if e := t.Elapsed(now); e > 0 {
		parts = append(parts, "clears "+render.Elapsed(e))
	}
	if len(parts) == 0 {
		return "Confirm reset to To-Do?"
	}
	return "Confirm reset? " + strings.Join(parts, ", ")
}

// renderBoardColumns lays out the selected Project's Tasks in the four board
// columns. Each column is built to exactly boardHeight lines of the same width so
// the tinted separators form continuous full-height rules; too-narrow terminals
// degrade to a stacked fallback instead of crushing the columns together.
func (m model) renderBoardColumns(goalID int, now time.Time, width, height int) string {
	buckets := m.boardColumnBuckets(goalID, now)

	colW, ok := boardColumnWidth(width)
	if !ok {
		return m.renderBoardStacked(buckets, now, width)
	}

	blocks := make([][]string, len(boardColumns))
	for i, col := range boardColumns {
		focused := i == m.boardCol
		selRow := -1
		armed := false
		if focused {
			selRow = boardClampRow(m.boardRowMem[i], len(buckets[i]))
			armed = m.boardArmed && len(buckets[i]) > 0
		}
		blocks[i] = m.boardColumnLines(col, buckets[i], now, colW, height, focused, selRow, armed)
	}

	var b strings.Builder
	for row := 0; row < height; row++ {
		for i, col := range boardColumns {
			b.WriteString(blocks[i][row])
			if i < len(boardColumns)-1 {
				b.WriteString(boardSeparator(col))
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// boardColumnWidth divides the available width into four equal columns after
// reserving the three separators, reporting whether the result is wide enough for
// the framed layout (false asks the caller to degrade to the stacked fallback).
func boardColumnWidth(width int) (int, bool) {
	inner := width - boardSeparatorWidth*(len(boardColumns)-1)
	colW := inner / len(boardColumns)
	if colW < minBoardColWidth {
		return colW, false
	}
	return colW, true
}

// boardSeparator is the continuous vertical rule drawn to the right of a column,
// tinted in that column's palette colour (ADR-0024) with an equal-margin space on
// each side.
func boardSeparator(col domain.BoardColumn) string {
	return " " + colorStyle(render.BoardColumnTone(col)).Render("│") + " "
}

// boardColumnLines renders one column as exactly `height` lines of width colW: a
// tinted header (with its Task count), then a scrolling window of cards, then blank
// padding. The focused column scroll-follows its selected card so it stays visible
// (uncapped — every card is reachable by moving the cursor); unfocused columns
// render from the top. Clipped columns keep a compact `↑`/`↓ N more` hint. An empty
// column shows a quiet `—` placeholder.
func (m model) boardColumnLines(col domain.BoardColumn, tasks []domain.Task, now time.Time, colW, height int, focused bool, selRow int, armed bool) []string {
	tone := render.BoardColumnTone(col)
	lines := make([]string, 0, height)
	lines = append(lines, boardWidth(boardColumnHeader(col, tone, len(tasks), colW), colW))

	capacity := height - 1 // rows left for cards under the header
	if capacity < 0 {
		capacity = 0
	}

	if len(tasks) == 0 {
		if capacity > 0 {
			lines = append(lines, boardWidth(mutedStyle.Render("—"), colW))
		}
	} else {
		offset, count, up, down := boardViewport(len(tasks), capacity, selRow, focused)
		if up {
			lines = append(lines, boardWidth(boardScrollHint("↑", offset, colW), colW))
		}
		for j := 0; j < count && offset+j < len(tasks); j++ {
			idx := offset + j
			card := m.boardCardLine(tasks[idx], now, tone, colW)
			if focused && idx == selRow {
				lines = append(lines, boardSelectedCardCell(card, colW))
				if armed {
					lines = append(lines, m.boardFlyoutLines(col, colW)...)
				}
			} else {
				lines = append(lines, boardWidth(card, colW))
			}
		}
		if down {
			below := len(tasks) - (offset + count)
			lines = append(lines, boardWidth(boardScrollHint("↓", below, colW), colW))
		}
	}

	for len(lines) < height {
		lines = append(lines, boardWidth("", colW))
	}
	return lines[:height]
}

// boardWidth pads (or leaves) a rendered line to exactly colW display columns so the
// tinted separators join into continuous full-height rules. Card and header content
// is pre-truncated to colW, so this only ever pads.
func boardWidth(line string, colW int) string {
	return lipgloss.NewStyle().Width(colW).Render(line)
}

// boardSelectedCardCell draws the cursor's card with the app selection band
// (render.SelectionStyle) laid under the card's preserved Eisenhower flag colour and
// column tint — the background sits beneath the existing foregrounds rather than
// flattening them to plain text.
func boardSelectedCardCell(card string, colW int) string {
	sel := render.SelectionStyle()
	band := lipgloss.NewStyle().Background(lipgloss.Color(sel.Background))
	return renderOverviewBackgroundLine(band, sel.Background, boardWidth(card, colW))
}

// boardFlyoutLines renders the armed card's transition chips as a single line
// tucked under the selected card (accordion-style), each chip in its action-palette
// colour with the highlighted one carrying the selection band. It is truncated to
// the column width so it never disturbs the tinted separators.
func (m model) boardFlyoutLines(col domain.BoardColumn, colW int) []string {
	chips := boardColumnTransitions(col)
	if len(chips) == 0 {
		return nil
	}
	sel := m.boardChipSel
	if sel < 0 || sel >= len(chips) {
		sel = 0
	}
	rendered := make([]string, 0, len(chips))
	for i, tr := range chips {
		rendered = append(rendered, boardTransitionChip(tr, i == sel))
	}
	line := lipgloss.NewStyle().MaxWidth(colW).Render(strings.Join(rendered, " "))
	return []string{boardWidth(line, colW)}
}

// boardTransitionChip renders one `[Label]` chip in its action-palette colour; the
// selected chip keeps that foreground colour but gains the app selection band, so
// the highlight reads as a cursor rather than a recolour (ADR-0015).
func boardTransitionChip(tr boardTransition, selected bool) string {
	style := colorStyle(boardTransitionTone(tr))
	if selected {
		sel := render.SelectionStyle()
		style = style.Background(lipgloss.Color(sel.Background)).Bold(sel.Bold)
	}
	return style.Render("[" + boardTransitionLabel(tr) + "]")
}

// boardScrollHint is a compact muted marker that more cards are clipped above/below
// a scrolling column (arrow + hidden count), truncated to the column width.
func boardScrollHint(arrow string, hidden, colW int) string {
	return mutedStyle.Render(truncate(fmt.Sprintf("%s %d more", arrow, hidden), colW))
}

// boardClampRow keeps a row index within [0, n-1], returning 0 for an empty column.
func boardClampRow(row, n int) int {
	if n <= 0 {
		return 0
	}
	if row < 0 {
		return 0
	}
	if row > n-1 {
		return n - 1
	}
	return row
}

// boardViewport decides which slice of a column's cards is visible within capacity
// card rows. The focused column scroll-follows its selected row (kept visible);
// unfocused columns render from the top. Clipping reserves a row for the ↑/↓ hint,
// so up/down report whether cards are hidden above/below the window.
func boardViewport(n, capacity, sel int, focused bool) (offset, count int, up, down bool) {
	if capacity <= 0 {
		return 0, 0, false, false
	}
	if n <= capacity {
		return 0, n, false, false
	}
	if !focused {
		// Top-anchored: show the top cards, one row reserved for the ↓ hint.
		return 0, capacity - 1, false, true
	}
	// Focused overflow: scroll-follow the selection, reserving hint rows as the
	// window clips above/below. Iterate to a stable card count (converges fast).
	count = capacity
	offset = 0
	for i := 0; i < len(boardColumns)+2; i++ {
		offset = boardFollowOffset(offset, sel, count, n)
		up = offset > 0
		down = offset+count < n
		next := capacity - boardBoolToInt(up) - boardBoolToInt(down)
		if next < 1 {
			next = 1
		}
		if next == count {
			break
		}
		count = next
	}
	offset = boardFollowOffset(offset, sel, count, n)
	up = offset > 0
	down = offset+count < n
	return offset, count, up, down
}

// boardFollowOffset clamps a scroll offset so the selected row stays inside the
// `count` visible rows, never scrolling past the final full window.
func boardFollowOffset(offset, sel, count, n int) int {
	if count < 1 {
		count = 1
	}
	if offset > sel {
		offset = sel
	}
	if sel >= offset+count {
		offset = sel - count + 1
	}
	if maxOffset := n - count; offset > maxOffset {
		offset = maxOffset
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

func boardBoolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// boardColumnHeader is a column's tinted, bold name plus a muted Task count,
// truncated so it never overflows the column width.
func boardColumnHeader(col domain.BoardColumn, tone render.ANSI256, count, colW int) string {
	name := truncate(boardColumnName(col), colW)
	header := colorStyle(tone).Bold(true).Render(name)
	if count > 0 {
		countStr := fmt.Sprintf(" (%d)", count)
		if lipgloss.Width(name)+len(countStr) <= colW {
			header += mutedStyle.Render(countStr)
		}
	}
	return header
}

// boardCardLine renders a Task as a single card: a leading Eisenhower quadrant
// flag (from the shared internal/matrix palette) then the title tinted in the
// column colour, truncated to fit. There is deliberately no `[state]` text — the
// column and tint carry the board position (ADR-0024).
func (m model) boardCardLine(t domain.Task, now time.Time, tone render.ANSI256, colW int) string {
	flag := matrixLegendFlagFor(domain.QuadrantOf(t, now))
	titleWidth := colW - 2 // flag + separating space
	if titleWidth < 1 {
		titleWidth = 1
	}
	return flag + " " + colorStyle(tone).Render(truncate(t.Title, titleWidth))
}

// renderBoardStacked is the narrow-width fallback: the four columns rendered top to
// bottom as tinted headers with indented cards, so a cramped terminal stays legible
// instead of wrapping columns into each other. All cards render (uncapped); the
// cursor's selected card still carries the selection band.
func (m model) renderBoardStacked(buckets [][]domain.Task, now time.Time, width int) string {
	var b strings.Builder
	for i, col := range boardColumns {
		tone := render.BoardColumnTone(col)
		colTasks := buckets[i]
		b.WriteString(boardColumnHeader(col, tone, len(colTasks), width))
		b.WriteString("\n")
		if len(colTasks) == 0 {
			b.WriteString(mutedStyle.Render("  —"))
			b.WriteString("\n")
			continue
		}
		selRow := -1
		if i == m.boardCol {
			selRow = boardClampRow(m.boardRowMem[i], len(colTasks))
		}
		for row, t := range colTasks {
			card := "  " + m.boardCardLine(t, now, tone, width-2)
			if row == selRow {
				card = boardSelectedCardCell(card, width)
				b.WriteString(card)
				b.WriteString("\n")
				if m.boardArmed {
					for _, fly := range m.boardFlyoutLines(col, width-2) {
						b.WriteString("  ")
						b.WriteString(fly)
						b.WriteString("\n")
					}
				}
				continue
			}
			b.WriteString(card)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// boardProjectTasks returns every Task belonging to the Project (any lifecycle);
// the caller buckets them by board column and drops the Abandoned (BoardNone) ones.
func (m model) boardProjectTasks(projectID int) []domain.Task {
	var out []domain.Task
	for _, t := range m.state.ListTasks() {
		if t.ProjectID == projectID {
			out = append(out, t)
		}
	}
	return out
}

// boardBucket selects the Tasks whose classified board column matches col. Tasks
// classified BoardNone (Abandoned) match no column and so fall out entirely.
func boardBucket(tasks []domain.Task, col domain.BoardColumn) []domain.Task {
	var out []domain.Task
	for _, t := range tasks {
		if t.BoardColumn() == col {
			out = append(out, t)
		}
	}
	return out
}

// sortBoardColumn orders a column's Tasks for display: To-Do / In-Progress /
// In-Review sort by live Urgency descending (ties broken by soonest Scheduled
// Deadline), while Done sorts most-recently-finished first.
func sortBoardColumn(col domain.BoardColumn, tasks []domain.Task, now time.Time) {
	if col == domain.BoardDone {
		sort.SliceStable(tasks, func(a, b int) bool {
			return boardFinishedAfter(tasks[a], tasks[b])
		})
		return
	}
	sort.SliceStable(tasks, func(a, b int) bool {
		ua, ub := tasks[a].EffectiveUrgency(now), tasks[b].EffectiveUrgency(now)
		if ua != ub {
			return ua > ub
		}
		return boardSoonerDeadline(tasks[a], tasks[b])
	})
}

// boardFinishedAfter reports whether a finished more recently than b; a Task with
// no FinishedAt (defensive — Done Tasks are stamped) sorts last.
func boardFinishedAfter(a, b domain.Task) bool {
	switch {
	case a.FinishedAt == nil:
		return false
	case b.FinishedAt == nil:
		return true
	default:
		return a.FinishedAt.After(*b.FinishedAt)
	}
}

// boardSoonerDeadline reports whether a's Scheduled Deadline is sooner than b's; a
// Task with no deadline sorts last.
func boardSoonerDeadline(a, b domain.Task) bool {
	switch {
	case a.DueDate == nil:
		return false
	case b.DueDate == nil:
		return true
	default:
		return a.DueDate.Before(*b.DueDate)
	}
}
