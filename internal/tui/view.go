// SPDX-License-Identifier: GPL-2.0-only

package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/charmbracelet/lipgloss"

	"github.com/ryangao/lazyunits/internal/service"
)

var (
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	dimStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	selectedItem = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	disabledItem = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	enabledItem  = lipgloss.NewStyle().Foreground(lipgloss.Color("120"))
	floatStyle   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("212")).
			Padding(0, 1).
			Bold(true)
	labelStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("245"))
)

// renderListColumn renders column 1: the service list, plus the floating
// filter input overlaid at the top when filtering.
func (m *Model) renderListColumn(w, h int) string {
	if w < 1 || h < 1 {
		return ""
	}
	header := titleStyle.Render(" Services ")
	if m.filtering {
		header += dimStyle.Render(" (filtered)")
	}

	var lines []string
	lines = append(lines, header)

	// Filter box pushes the services list down when filtering.
	if m.filtering && w >= 8 {
		box := floatStyle.Width(w - 4).Render(truncate(m.query+"▏", w-6))
		lines = append(lines, strings.Split(box, "\n")...)
	}

	if len(m.services) == 0 {
		lines = append(lines, dimStyle.Render(" no user services found"))
	} else if len(m.filtered) == 0 {
		lines = append(lines, dimStyle.Render(" no matches"))
	}
	// The divider occupies a display row, not a place in the selectable list.
	divider := -1
	for i, s := range m.filtered {
		if s.Transient {
			if i > 0 {
				divider = i
			}
			break
		}
	}
	rows, cursorRow := len(m.filtered), m.cursor
	if divider >= 0 {
		rows++
		if m.cursor >= divider {
			cursorRow++
		}
	}
	start := max(0, cursorRow-max(1, h-len(lines))+1)
	for row := start; row < rows && len(lines) < h; row++ {
		i := row
		if divider >= 0 {
			if row == divider {
				label := truncate("── Transient ", w)
				lines = append(lines, dimStyle.Render(label+strings.Repeat("─", w-lipgloss.Width(label))))
				continue
			}
			if row > divider {
				i--
			}
		}
		s := m.filtered[i]
		// Truncate the plain text BEFORE styling: truncating a styled
		// string can cut an ANSI escape sequence in half and leak the
		// highlight into subsequent rows.
		label := truncate(s.Label(), w-2)
		if i == m.cursor {
			lines = append(lines, selectedItem.Render("> "+label))
		} else {
			lines = append(lines, "  "+label)
		}
	}

	// Pad/clip to the column height.
	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}

	return lipgloss.NewStyle().Width(w).Height(h).Render(strings.Join(lines, "\n"))
}

// renderDetailColumn renders column 2: description, status and actions for
// the selected service.
func (m *Model) renderDetailColumn(w, h int) string {
	if w < 1 || h < 1 {
		return ""
	}
	name := m.selectedName()
	if name == "" {
		return lipgloss.NewStyle().Width(w).Height(h).Render(dimStyle.Render(" no service selected"))
	}

	var lines []string
	sel := m.selected()
	lines = append(lines, titleStyle.Render(truncate(sel.Name, w)))
	lines = append(lines, "")
	lines = append(lines, labelStyle.Render("Description"))
	desc := sel.Description
	if desc == "" && m.stateOK && m.stateFor == name {
		desc = m.state.Description
	}
	if desc == "" {
		desc = dimStyle.Render("(none)")
	}
	lines = append(lines, wrap(desc, w-2)...)
	lines = append(lines, "")

	lines = append(lines, labelStyle.Render("Status"))
	switch {
	case m.loading:
		lines = append(lines, dimStyle.Render(" loading…"))
	case m.stateFor != name || !m.stateOK:
		lines = append(lines, dimStyle.Render(" unavailable"))
	default:
		st := m.state
		stateLine := st.ActiveState
		if st.SubState != "" {
			stateLine += " (" + st.SubState + ")"
		}
		if st.UnitFileState != "" {
			stateLine += " · " + st.UnitFileState
		}
		lines = append(lines, truncate(stateLine, w-2))
		for _, l := range statusLines(st.StatusText) {
			lines = append(lines, truncate("  "+l, w))
		}
	}
	lines = append(lines, "")

	lines = append(lines, labelStyle.Render("Actions"))
	items := service.Actions(m.state)
	for i, it := range items {
		label := it.Action.String()
		viewable := m.stateOK && m.stateFor == name && !m.loading
		enabled := alwaysAvailable(it.Action) || (viewable && it.Enabled)
		var row string
		if !enabled {
			row = disabledItem.Render("   " + label)
		} else if m.m == modeDetail && i == m.actionSel {
			row = enabledItem.Render("> " + label + " ")
		} else {
			row = "   " + label
		}
		lines = append(lines, truncate(row, w))
	}
	if m.m == modeList {
		lines = append(lines, "")
		lines = append(lines, dimStyle.Render(" enter to act"))
	}

	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	return lipgloss.NewStyle().Width(w).Height(h).Render(strings.Join(lines, "\n"))
}

func (m *Model) unitLines() []string {
	content := strings.ReplaceAll(m.unitContent, "\r\n", "\n")
	content = strings.ReplaceAll(ansi.Strip(content), "\t", "    ")
	content = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, content)
	return strings.Split(ansi.Hardwrap(content, max(1, m.width), true), "\n")
}

func (m *Model) handleUnitKey(key string) {
	page := max(1, m.height-2)
	switch key {
	case "esc", "left", "q":
		m.m, m.unitContent = modeDetail, ""
		return
	case "up":
		m.unitOffset--
	case "down":
		m.unitOffset++
	case "pgup":
		m.unitOffset -= page
	case "pgdown":
		m.unitOffset += page
	default:
		return
	}
	m.unitOffset = min(max(0, m.unitOffset), max(0, len(m.unitLines())-page))
}

func (m *Model) renderUnit() string {
	lines := m.unitLines()
	page := max(1, m.height-2)
	start := min(m.unitOffset, max(0, len(lines)-page))
	end := min(start+page, len(lines))
	title := titleStyle.Render(truncate(m.selectedName()+" · read-only", m.width))
	help := dimStyle.Render(truncate("↑/↓ scroll · PgUp/PgDn page · Esc back", m.width))
	return title + "\n" + strings.Join(lines[start:end], "\n") + "\n" + help
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}

func wrap(s string, w int) []string {
	if w < 4 {
		w = 4
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		cur := words[0]
		for _, word := range words[1:] {
			if len([]rune(cur))+1+len([]rune(word)) <= w {
				cur += " " + word
			} else {
				out = append(out, cur)
				cur = word
			}
		}
		out = append(out, cur)
	}
	return out
}

// statusLines extracts a compact set of lines from raw systemctl status output.
func statusLines(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var out []string
	sawActive := false
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			continue
		}
		out = append(out, l)
		if strings.HasPrefix(strings.TrimSpace(l), "Active:") {
			sawActive = true
			break
		}
	}
	if !sawActive && len(out) > 4 {
		out = out[:4]
	}
	return out
}
