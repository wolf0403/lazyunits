// SPDX-License-Identifier: GPL-2.0-only

// Package tui implements the multi-column Bubble Tea interface for
// lazyunits. It contains no systemd knowledge; everything goes through
// service.Manager.
package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/ryangao/lazyunits/internal/service"
)

// callTimeout bounds each systemctl invocation issued from the UI.
const callTimeout = 15 * time.Second

// Mode of the interface.
type mode int

const (
	modeList mode = iota
	modeDetail
	modeUnit
)

// Model is the root Bubble Tea model.
type Model struct {
	mgr service.Manager
	// prog is used to release/restore the terminal around foreground
	// children such as journalctl. Set via SetProgram after construction.
	prog   *tea.Program
	width  int
	height int

	services []service.Service
	filtered []service.Service
	cursor   int

	filtering bool
	query     string

	m       mode
	state   service.State
	stateOK bool
	// stateFor and gen guard against a slow response overwriting a newer
	// selection (name alone fails on A → B → A navigation, so responses are
	// tagged with an incrementing request generation).
	stateFor  string
	gen       int
	loading   bool
	actionSel int

	unitContent   string
	unitOffset    int
	pendingAction bool
	message       string
	messageIsErr  bool
}

// New returns the initial model. Use with tea.NewProgram.
func New(mgr service.Manager) *Model {
	return &Model{mgr: mgr, filtered: []service.Service{}}
}

// SetProgram attaches the running program so the model can suspend the TUI
// for foreground commands. Must be called before p.Run().
func (m *Model) SetProgram(p *tea.Program) {
	m.prog = p
}

type servicesMsg struct {
	services []service.Service
	err      error
}

type stateMsg struct {
	name  string
	gen   int
	state service.State
	err   error
}

type actionMsg struct {
	name string
	act  service.Action
	err  error
}

type showMsg struct {
	content string
	err     error
}

func (m *Model) Init() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		svcs, err := m.mgr.Discover(ctx)
		return servicesMsg{services: svcs, err: err}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case servicesMsg:
		if msg.err != nil {
			m.message, m.messageIsErr = msg.err.Error(), true
		}
		m.services = msg.services
		return m, m.applyFilter()

	case stateMsg:
		if msg.gen != m.gen || msg.name != m.selectedName() {
			return m, nil // stale response superseded by a newer request
		}
		m.loading = false
		m.state, m.stateOK = msg.state, msg.err == nil
		if msg.err != nil {
			m.message, m.messageIsErr = msg.err.Error(), true
		}
		m.actionSel = len(service.Actions(m.state)) - 1
		m.actionSel = m.nextAction(service.Actions(m.state), 1)
		return m, nil

	case actionMsg:
		m.pendingAction = false
		switch {
		case msg.err != nil:
			m.message, m.messageIsErr = msg.err.Error(), true
		case msg.act == service.ActionJournal:
			// Journal was closed by the user; nothing to announce.
			m.message, m.messageIsErr = "", false
		default:
			m.message, m.messageIsErr = msg.act.String()+" "+service.Service{Name: msg.name}.Label()+" done", false
		}
		return m, m.loadState(msg.name)

	case showMsg:
		m.pendingAction = false
		if msg.err != nil {
			m.message, m.messageIsErr = msg.err.Error(), true
			return m, nil
		}
		m.m, m.unitContent, m.unitOffset = modeUnit, msg.content, 0
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" || key == "ctrl+d" {
		return m, tea.Quit
	}
	if m.pendingAction {
		return m, nil // ignore input while an action is in flight
	}

	if m.m == modeUnit {
		m.handleUnitKey(key)
		return m, nil
	}
	if m.m == modeDetail {
		return m.handleDetailKey(key)
	}
	return m.handleListKey(msg, key)
}

func (m *Model) handleListKey(msg tea.KeyMsg, key string) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyRunes:
		// Start typing: open the floating filter input.
		if !m.filtering {
			m.filtering = true
			m.query = ""
		}
		m.query += string(msg.Runes)
		return m, m.applyFilter()
	case key == "backspace":
		if m.filtering {
			if r := []rune(m.query); len(r) > 0 {
				m.query = string(r[:len(r)-1])
			} else {
				m.filtering = false
			}
			return m, m.applyFilter()
		}
		return m, nil
	case key == "esc":
		if m.filtering {
			m.filtering, m.query = false, ""
			return m, m.applyFilter()
		}
		return m, nil
	case key == "up":
		if len(m.filtered) > 0 {
			m.cursor = (m.cursor - 1 + len(m.filtered)) % len(m.filtered)
			return m, m.loadSelected()
		}
	case key == "down":
		if len(m.filtered) > 0 {
			m.cursor = (m.cursor + 1) % len(m.filtered)
			return m, m.loadSelected()
		}
	case key == "enter" || key == "right":
		if m.selectedName() != "" {
			m.m = modeDetail
		}
	}
	return m, nil
}

func (m *Model) handleDetailKey(key string) (tea.Model, tea.Cmd) {
	items := service.Actions(m.state)
	switch key {
	case "esc", "left":
		m.m = modeList
	case "up":
		m.actionSel = m.nextAction(items, -1)
	case "down":
		m.actionSel = m.nextAction(items, +1)
	case "enter":
		if m.actionSel < 0 || m.actionSel >= len(items) {
			return m, nil
		}
		it := items[m.actionSel]
		svc := m.selected()
		if svc.Name == "" {
			return m, nil
		}
		// Journal and show are available even without a known state; other
		// actions require known state and must be enabled.
		if !alwaysAvailable(it.Action) && !(it.Enabled && m.stateOK) {
			return m, nil
		}
		m.message, m.messageIsErr = "", false
		if it.Action == service.ActionJournal {
			return m, m.runJournal(svc)
		}
		if it.Action == service.ActionShow {
			m.pendingAction = true
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
				defer cancel()
				content, err := m.mgr.Show(ctx, svc)
				return showMsg{content: content, err: err}
			}
		}
		m.pendingAction = true
		act := it.Action
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
			defer cancel()
			err := m.mgr.Run(ctx, act, svc)
			return actionMsg{name: svc.Name, act: act, err: err}
		}
	}
	return m, nil
}

// alwaysAvailable reports whether an action works without known service state.
func alwaysAvailable(act service.Action) bool {
	return act == service.ActionJournal || act == service.ActionShow
}

// nextAction returns the index of the next enabled action in the given
// direction, wrapping around; disabled actions are skipped. If none are
// enabled, the current selection is kept.
func (m *Model) nextAction(items []service.ActionItem, dir int) int {
	n := len(items)
	if n == 0 {
		return 0
	}
	i := m.actionSel
	for range n {
		i = (i + dir + n) % n
		if alwaysAvailable(items[i].Action) || (m.stateOK && items[i].Enabled) {
			return i
		}
	}
	return m.actionSel
}

// runJournal suspends the TUI, runs journalctl --follow in the foreground
// with the terminal attached, and restores the TUI when it exits.
func (m *Model) runJournal(svc service.Service) tea.Cmd {
	return func() tea.Msg {
		if m.prog != nil {
			m.prog.ReleaseTerminal()
		}
		err := m.mgr.Journal(context.Background(), svc)
		if m.prog != nil {
			m.prog.RestoreTerminal()
		}
		return actionMsg{name: svc.Name, act: service.ActionJournal, err: err}
	}
}

// applyFilter refilters the list, keeps the selection stable where possible,
// and returns a command loading the new selection's state.
func (m *Model) applyFilter() tea.Cmd {
	prev := m.selectedName()
	m.filtered = service.Filter(m.services, m.query)
	m.cursor = 0
	for i, s := range m.filtered {
		if s.Name == prev {
			m.cursor = i
			break
		}
	}
	m.m = modeList
	if name := m.selectedName(); name != prev && name != m.stateFor {
		m.loading = true
		return m.loadState(name)
	}
	return nil
}

// selectedName returns the currently highlighted service name ("" if none).
func (m *Model) selectedName() string {
	if m.cursor >= 0 && m.cursor < len(m.filtered) {
		return m.filtered[m.cursor].Name
	}
	return ""
}

func (m *Model) selected() service.Service {
	if n := m.selectedName(); n != "" {
		for _, s := range m.filtered {
			if s.Name == n {
				return s
			}
		}
	}
	return service.Service{}
}

// loadState returns a command fetching state for the named service, tagged
// with a fresh generation so stale responses are discarded.
func (m *Model) loadState(name string) tea.Cmd {
	if name == "" {
		return nil
	}
	var svc service.Service
	for _, s := range m.services {
		if s.Name == name {
			svc = s
			break
		}
	}
	m.gen++
	gen := m.gen
	m.stateFor = name
	m.state, m.stateOK = service.State{}, false
	m.actionSel = m.nextAction(service.Actions(m.state), 1)
	m.loading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
		defer cancel()
		st, err := m.mgr.State(ctx, svc)
		return stateMsg{name: name, gen: gen, state: st, err: err}
	}
}

// loadSelected returns a command fetching state for the current selection.
func (m *Model) loadSelected() tea.Cmd {
	return m.loadState(m.selectedName())
}

// View renders the multi-column interface.
func (m *Model) View() string {
	if m.width == 0 {
		return "loading…"
	}

	if m.m == modeUnit {
		return m.renderUnit()
	}

	colW := m.width / 2
	if colW < 20 {
		colW = 20
	}
	rightW := m.width - colW
	if rightW < 20 {
		rightW = 20
		colW = m.width - rightW
	}
	bodyH := m.height - 2 // reserve one line for the status/help bar
	if bodyH < 3 {
		bodyH = 3
	}

	left := m.renderListColumn(colW, bodyH)
	right := m.renderDetailColumn(rightW, bodyH)

	body := lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	bar := m.renderBar()
	return lipgloss.JoinVertical(lipgloss.Left, body, bar)
}

func (m *Model) renderBar() string {
	help := "↑/↓ select · type to filter · enter: actions · esc: back · ctrl+c quit"
	if m.pendingAction {
		help = "working…"
	}
	s := lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render(help)
	if m.message != "" {
		c := "245"
		if m.messageIsErr {
			c = "196"
		}
		s += "  |  " + lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render(m.message)
	}
	return s
}
