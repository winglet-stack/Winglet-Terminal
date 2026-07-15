package tui

import (
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"wingletterminal/internal/domain"
)

type quotaMenuSection int

const (
	quotaMenuSetQuota quotaMenuSection = iota
	quotaMenuSetPenalty
	quotaMenuResetPoints
	quotaMenuDisableQuota
	quotaMenuSectionCount
)

type quotaMenu struct {
	selected int
	expanded int

	mode    domain.QuotaMode
	target  string
	penalty string

	resetYes   bool
	disableYes bool

	err string
}

func (m *model) openQuotaMenu() {
	config := m.state.DailyQuotaConfig
	mode := config.Mode
	if mode != domain.QuotaModeTaskCount {
		mode = domain.QuotaModePoints
	}
	target := ""
	if config.Target > 0 {
		target = strconv.Itoa(config.Target)
	}
	m.goalHomeFocus = goalHomeFocusQuota
	m.quotaMenu = &quotaMenu{
		expanded: -1,
		mode:     mode,
		target:   target,
		penalty:  strconv.Itoa(config.Penalty),
	}
}

func (m model) updateQuotaMenu(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.quotaMenu == nil {
		return m, nil
	}
	menu := m.quotaMenu
	switch msg.String() {
	case "m":
		m.quotaMenu = nil
		return m, nil
	case "esc":
		if menu.expanded >= 0 {
			menu.expanded = -1
			menu.err = ""
			return m, nil
		}
		m.quotaMenu = nil
		return m, nil
	case "up", "k":
		if menu.selected > 0 {
			menu.selected--
		}
		menu.expanded = -1
		menu.err = ""
		return m, nil
	case "down", "j":
		if menu.selected < int(quotaMenuSectionCount)-1 {
			menu.selected++
		}
		menu.expanded = -1
		menu.err = ""
		return m, nil
	case "left", "h", "right", "l":
		m.moveQuotaMenuChip()
		return m, nil
	case "enter":
		if menu.expanded != menu.selected {
			menu.expanded = menu.selected
			menu.err = ""
			return m, nil
		}
		return m.commitQuotaMenuSection()
	}

	if menu.expanded == int(quotaMenuSetQuota) || menu.expanded == int(quotaMenuSetPenalty) {
		switch msg.Type {
		case tea.KeyBackspace:
			menu.err = ""
			if menu.expanded == int(quotaMenuSetQuota) {
				menu.target = trimLastRune(menu.target)
			} else {
				menu.penalty = trimLastRune(menu.penalty)
			}
		case tea.KeyRunes:
			menu.err = ""
			if menu.expanded == int(quotaMenuSetQuota) {
				menu.target += string(msg.Runes)
			} else {
				menu.penalty += string(msg.Runes)
			}
		}
	}
	return m, nil
}

func (m *model) moveQuotaMenuChip() {
	menu := m.quotaMenu
	if menu == nil || menu.expanded != menu.selected {
		return
	}
	switch quotaMenuSection(menu.selected) {
	case quotaMenuSetQuota:
		if menu.mode == domain.QuotaModePoints {
			menu.mode = domain.QuotaModeTaskCount
		} else {
			menu.mode = domain.QuotaModePoints
		}
	case quotaMenuResetPoints:
		menu.resetYes = !menu.resetYes
	case quotaMenuDisableQuota:
		menu.disableYes = !menu.disableYes
	}
	menu.err = ""
}

func (m model) commitQuotaMenuSection() (tea.Model, tea.Cmd) {
	menu := m.quotaMenu
	if menu == nil {
		return m, nil
	}
	switch quotaMenuSection(menu.selected) {
	case quotaMenuSetQuota:
		target, ok := parseQuotaMenuInt(menu.target, 1)
		if !ok {
			menu.err = "target must be an integer >= 1"
			return m, nil
		}
		penalty := m.state.DailyQuotaConfig.Penalty
		if parsed, ok := parseQuotaMenuInt(menu.penalty, 0); ok {
			penalty = parsed
		}
		if err := m.state.ConfigureDailyQuota(menu.mode, target, penalty, m.clock.Now()); err != nil {
			menu.err = quotaMenuDomainError(err)
			return m, nil
		}
		menu.target = strconv.Itoa(target)
		menu.penalty = strconv.Itoa(penalty)
		menu.err = ""
		menu.expanded = -1
		m.saveErr = m.save()
	case quotaMenuSetPenalty:
		penalty, ok := parseQuotaMenuInt(menu.penalty, 0)
		if !ok {
			menu.err = "penalty must be an integer >= 0"
			return m, nil
		}
		target, ok := parseQuotaMenuInt(menu.target, 1)
		if !ok {
			menu.err = "set quota target first"
			return m, nil
		}
		if err := m.state.ConfigureDailyQuota(menu.mode, target, penalty, m.clock.Now()); err != nil {
			menu.err = quotaMenuDomainError(err)
			return m, nil
		}
		menu.penalty = strconv.Itoa(penalty)
		menu.err = ""
		menu.expanded = -1
		m.saveErr = m.save()
	case quotaMenuResetPoints:
		if !menu.resetYes {
			menu.expanded = -1
			menu.err = ""
			return m, nil
		}
		if err := m.state.ResetAvailable(); err != nil {
			menu.err = quotaMenuDomainError(err)
			return m, nil
		}
		menu.err = ""
		menu.expanded = -1
		m.saveErr = m.save()
	case quotaMenuDisableQuota:
		if !menu.disableYes {
			menu.expanded = -1
			menu.err = ""
			return m, nil
		}
		m.state.DisableDailyQuota()
		m.quotaMenu = nil
		m.saveErr = m.save()
	}
	return m, nil
}

func parseQuotaMenuInt(value string, minimum int) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < minimum {
		return 0, false
	}
	return n, true
}

func quotaMenuDomainError(err error) string {
	switch {
	case errors.Is(err, domain.ErrInvalidQuotaTarget):
		return "target must be an integer >= 1"
	case errors.Is(err, domain.ErrInvalidQuotaPenalty):
		return "penalty must be an integer >= 0"
	default:
		return err.Error()
	}
}

func (m model) renderQuotaMenu() string {
	if m.quotaMenu == nil {
		return ""
	}
	sections := []struct {
		title string
		body  string
	}{
		{"Set Quota", m.renderQuotaSetQuotaBody()},
		{"Set Penalty", m.renderQuotaSetPenaltyBody()},
		{"Reset Points", m.renderQuotaResetBody()},
		{"Disable Quota", m.renderQuotaDisableBody()},
	}

	var b strings.Builder
	for i, section := range sections {
		if i > 0 {
			b.WriteString("\n")
		}
		marker := "[+]"
		if m.quotaMenu.expanded == i {
			marker = "[-]"
		}
		line := marker + " " + section.title
		if m.quotaMenu.selected == i {
			b.WriteString(selectedStyle.Render("> " + line))
		} else {
			b.WriteString("  ")
			b.WriteString(bucketStyle.Render(line))
		}
		if m.quotaMenu.expanded == i {
			b.WriteString("\n")
			b.WriteString("    ")
			b.WriteString(section.body)
			if m.quotaMenu.err != "" {
				b.WriteString("\n")
				b.WriteString("    ")
				b.WriteString(errorStyle.Render(m.quotaMenu.err))
			}
		}
	}
	return b.String()
}

func (m model) renderQuotaSetQuotaBody() string {
	menu := m.quotaMenu
	if menu == nil {
		return ""
	}
	return m.quotaMenuChip("[Points]", menu.mode == domain.QuotaModePoints) + " " +
		m.quotaMenuChip("[Task count]", menu.mode == domain.QuotaModeTaskCount) + "  " +
		promptStyle.Render("Target: ") + inputStyle.Render(menu.target) + inputStyle.Render("|")
}

func (m model) renderQuotaSetPenaltyBody() string {
	if m.quotaMenu == nil {
		return ""
	}
	return promptStyle.Render("Penalty: ") + inputStyle.Render(m.quotaMenu.penalty) + inputStyle.Render("|")
}

func (m model) renderQuotaResetBody() string {
	if m.quotaMenu == nil {
		return ""
	}
	return m.quotaMenuChip("[yes]", m.quotaMenu.resetYes) + " " + m.quotaMenuChip("[no]", !m.quotaMenu.resetYes)
}

func (m model) renderQuotaDisableBody() string {
	if m.quotaMenu == nil {
		return ""
	}
	return m.quotaMenuChip("[yes]", m.quotaMenu.disableYes) + " " + m.quotaMenuChip("[no]", !m.quotaMenu.disableYes)
}

func (m model) quotaMenuChip(label string, selected bool) string {
	if selected {
		return selectedStyle.Render(label)
	}
	return mutedStyle.Render(label)
}
