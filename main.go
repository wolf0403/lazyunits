// SPDX-License-Identifier: GPL-2.0-only

// lazyunits is a TUI for managing systemd user service units found under
// ~/.config/systemd/user.
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ryangao/lazyunits/internal/service"
	"github.com/ryangao/lazyunits/internal/tui"
)

func main() {
	dir, err := service.UserUnitDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "lazyunits: cannot determine user unit directory:", err)
		os.Exit(1)
	}

	mgr := service.NewSystemdManager(service.ExecRunner{}, dir)
	m := tui.New(mgr)
	p := tea.NewProgram(m, tea.WithAltScreen())
	m.SetProgram(p)
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "lazyunits:", err)
		os.Exit(1)
	}
}
