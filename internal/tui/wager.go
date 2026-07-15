package tui

import (
	"wingletterminal/internal/domain"
	"wingletterminal/internal/render"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// wagerStep identifies one screen of the Wager placement form (Issue 017): pick a
// kind, enter a stake, then enter the kind-specific target.
type wagerStep int

const (
	wagerStepKind   wagerStep = iota // choose Time vs Date
	wagerStepStake                   // enter the stake (points)
	wagerStepTarget                  // enter the target (a duration or a date)
)

// wagerForm is the live Wager placement form (Issue 017): a small state machine
// over the shipped escrow domain (PlaceTimeWager / PlaceDateWager). It collects a
// kind, a stake, and a kind-specific target, then places the Wager — it adds no new
// wager rules; the domain stays the single authority on what is legal. It is nil
// when no form is open.
type wagerForm struct {
	taskID         int              // the Task the Wager will attach to
	step           wagerStep        // current step
	kind           domain.WagerKind // chosen kind (kindCur selects it on the kind step)
	kindCur        int              // cursor in the kind picker (0 == Time, 1 == Date)
	stake          string           // stake buffer (wagerStepStake)
	target         string           // target buffer (wagerStepTarget)
	dateYear       int              // uneditable year prefix for Date targets
	dateDefaultTOD domain.TimeOfDay // time applied when Date target omits HH:MM
	dateSeeded     bool             // true after the Date target seed is prepared
	err            string           // inline parse/rejection error, "" when clear
}

func (m *model) startWagerPlacement(taskID int) {
	m.setTaskStateEditorExpanded(taskID, false)
	if m.titleEditor != nil && m.titleEditor.taskID == taskID {
		m.titleEditor = nil
	}
	if m.deadlineEditor != nil && m.deadlineEditor.taskID == taskID {
		m.deadlineEditor = nil
	}
	m.wager = &wagerForm{taskID: taskID}
}

// updateWager routes a key to the handler for the placement form's current step
// (Issue 017). Esc on the kind step closes the form; on a later step it steps back.
func (m model) updateWager(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.wager.step {
	case wagerStepKind:
		return m.updateWagerKind(msg)
	case wagerStepStake:
		return m.updateWagerStake(msg)
	default: // wagerStepTarget
		return m.updateWagerTarget(msg)
	}
}

// updateWagerKind drives the kind picker: move the cursor between Time and Date,
// Enter records the kind and advances to the stake, Esc cancels the whole form.
func (m model) updateWagerKind(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.wager
	switch msg.String() {
	case "up", "k":
		if f.kindCur > 0 {
			f.kindCur--
		}
	case "down", "j":
		if f.kindCur < 1 {
			f.kindCur++
		}
	case "enter":
		f.kind = domain.WagerKind(f.kindCur) // WagerTime == 0, WagerDate == 1
		f.err = ""
		f.target = ""
		f.dateSeeded = false
		f.step = wagerStepStake
	case "esc":
		m.wager = nil
	}
	return m, nil
}

// updateWagerStake captures the stake. Enter advances once it parses as a whole
// number (the domain enforces the ≥1 rule at placement); Esc steps back to the kind.
func (m model) updateWagerStake(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.wager
	switch msg.Type {
	case tea.KeyEnter:
		if _, err := strconv.Atoi(strings.TrimSpace(f.stake)); err != nil {
			f.err = "stake must be a whole number of points"
			return m, nil
		}
		f.err = ""
		if f.kind == domain.WagerDate {
			m.seedWagerDateTarget(f)
		}
		f.step = wagerStepTarget
	case tea.KeyEsc:
		f.err = ""
		f.step = wagerStepKind
	case tea.KeyBackspace:
		if r := []rune(f.stake); len(r) > 0 {
			f.stake = string(r[:len(r)-1])
		}
	case tea.KeyRunes:
		f.stake += string(msg.Runes)
	}
	return m, nil
}

// updateWagerTarget captures the kind-specific target. Enter submits the placement;
// Esc steps back to the stake.
func (m model) updateWagerTarget(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	f := m.wager
	switch msg.Type {
	case tea.KeyEnter:
		return m.submitWager()
	case tea.KeyEsc:
		f.err = ""
		f.step = wagerStepStake
	case tea.KeyBackspace:
		if r := []rune(f.target); len(r) > 0 {
			f.target = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		f.target += " "
	case tea.KeyRunes:
		f.target += string(msg.Runes)
	}
	return m, nil
}

// submitWager parses the collected stake and kind-specific target, then places the
// Wager through the shipped escrow domain (PlaceTimeWager / PlaceDateWager — no new
// rules). A parse failure or any domain rejection (closed Task, an already-active
// Wager, an invalid stake/target, or insufficient available points) is shown inline
// with no points moved. On success the stake is reserved into escrow, the change
// autosaves (ADR-0006), and the form closes so the updated Wager, balance, and
// list badge all read live.
func (m model) submitWager() (tea.Model, tea.Cmd) {
	f := m.wager
	stake, err := strconv.Atoi(strings.TrimSpace(f.stake))
	if err != nil {
		f.err = "stake must be a whole number of points"
		f.step = wagerStepStake
		return m, nil
	}
	target := strings.TrimSpace(f.target)

	switch f.kind {
	case domain.WagerDate:
		year := f.dateYear
		if year == 0 {
			year = m.clock.Now().Year()
		}
		defaultTOD := f.dateDefaultTOD
		if !f.dateSeeded {
			defaultTOD = domain.TimeOfDay{Hour: 23, Minute: 59}
		}
		deadline, perr := render.ParsePrefilledDateDeadlineWithDefaultTime(target, year, m.clock.Now(), defaultTOD)
		if perr != nil {
			f.err = perr.Error()
			return m, nil
		}
		if _, err := m.state.PlaceDateWager(f.taskID, stake, deadline, m.clock); err != nil {
			f.err = err.Error()
			return m, nil
		}
	default: // WagerTime
		dur, perr := time.ParseDuration(target)
		if perr != nil {
			f.err = "duration must be like 30m or 2h"
			return m, nil
		}
		if _, err := m.state.PlaceTimeWager(f.taskID, stake, dur, m.clock); err != nil {
			f.err = err.Error()
			return m, nil
		}
	}

	m.saveErr = m.save()
	m.wager = nil
	return m, nil
}

func (m model) seedWagerDateTarget(f *wagerForm) {
	f.dateYear = m.clock.Now().Year()
	f.dateDefaultTOD = domain.TimeOfDay{Hour: 23, Minute: 59}
	if task, ok := m.state.TaskByID(f.taskID); ok && task.DueDate != nil {
		f.dateYear = task.DueDate.Year()
		f.dateDefaultTOD = domain.TimeOfDay{Hour: task.DueDate.Hour(), Minute: task.DueDate.Minute()}
		if strings.TrimSpace(f.target) == "" {
			f.target = task.DueDate.Format("02-01 15:04")
		}
	}
	f.dateSeeded = true
}

// renderWager draws the Wager placement form with inline parse or domain errors.
// Placement itself runs through the shipped escrow domain and adds no new rules.
func (m model) renderWager() string {
	f := m.wager
	title := "Task"
	if t, ok := m.state.TaskByID(f.taskID); ok {
		title = t.Title
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("Place Wager"))
	b.WriteString("  ")
	b.WriteString(mutedStyle.Render(title))
	b.WriteString("\n\n")
	b.WriteString(mutedStyle.Render(render.Balance(m.state.Balance)))
	b.WriteString("\n\n")

	switch f.step {
	case wagerStepKind:
		b.WriteString(promptStyle.Render("How is the wager judged?"))
		b.WriteString("\n\n")
		descs := []string{
			"Time — finish under a wagered duration",
			"Date — finish before a chosen date",
		}
		for i, d := range descs {
			if i == f.kindCur {
				b.WriteString(selectedStyle.Render("> " + d))
			} else {
				b.WriteString("  " + goalStyle.Render(d))
			}
			b.WriteString("\n")
		}
		b.WriteString(mutedStyle.Render("even money (1:1); the stake is reserved in escrow"))
	case wagerStepStake:
		b.WriteString(promptStyle.Render("Stake — how many points?"))
		b.WriteString("\n\n")
		b.WriteString(inputFieldValue("Stake: ", f.stake))
	case wagerStepTarget:
		if f.kind == domain.WagerDate {
			b.WriteString(promptStyle.Render("Finish by (DD-MM, optionally HH:MM)"))
			b.WriteString("\n\n")
			prefix := strconv.Itoa(f.dateYear) + " "
			b.WriteString(promptStyle.Render(prefix))
			b.WriteString(inputFieldValue("By: ", f.target))
		} else {
			b.WriteString(promptStyle.Render("Finish within (e.g. 30m, 2h)"))
			b.WriteString("\n\n")
			b.WriteString(inputFieldValue("Within: ", f.target))
		}
	}

	if f.err != "" {
		b.WriteString("\n\n")
		b.WriteString(errorStyle.Render("⚠ " + f.err))
	}
	return b.String()
}
