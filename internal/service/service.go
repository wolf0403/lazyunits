// SPDX-License-Identifier: GPL-2.0-only

// Package service handles discovery, inspection and control of systemd
// user service units. It contains no UI logic.
package service

import (
	"context"
	"sort"
	"strings"
)

// Service is a discovered systemd user service unit file.
type Service struct {
	// Name is the unit file name, e.g. "gufo.service".
	Name string
	// Path is the absolute path of the unit file.
	Path string
	// Description is the Description= field from the [Unit] section
	// (empty if not present or the file could not be read).
	Description string
}

// Label returns the service name without the ".service" suffix.
func (s Service) Label() string {
	return strings.TrimSuffix(s.Name, ".service")
}

// State is the runtime state of a service, gathered from
// `systemctl --user show` and `systemctl --user status`.
type State struct {
	// ActiveState is the systemd ActiveState (e.g. "active", "inactive",
	// "failed"). Empty if unknown.
	ActiveState string
	// SubState is the systemd SubState (e.g. "running", "dead"). Empty if unknown.
	SubState string
	// UnitFileState is the systemd UnitFileState (e.g. "enabled",
	// "disabled", "static", "masked"). Empty if unknown.
	UnitFileState string
	// StatusText is the raw (ANSI-stripped) `systemctl --user status` output.
	StatusText string
	// Err is non-nil if the state could not be determined. Unknown states
	// are never silently collapsed into inactive/disabled.
	Err error
}

// Action is a service action the user can trigger.
type Action int

const (
	ActionStart Action = iota
	ActionStop
	ActionEnable
	ActionDisable
	// ActionJournal is not a state change: it attaches the terminal to
	// `journalctl --user -u <unit> --follow` until the user quits it.
	ActionJournal
	// ActionEdit opens the unit file in $EDITOR with the terminal attached;
	// if the file was modified, `systemctl --user daemon-reload` is run.
	ActionEdit
)

// String returns the systemctl verb for the action.
func (a Action) String() string {
	switch a {
	case ActionStart:
		return "start"
	case ActionStop:
		return "stop"
	case ActionEnable:
		return "enable"
	case ActionDisable:
		return "disable"
	case ActionJournal:
		return "journal"
	case ActionEdit:
		return "edit"
	default:
		return "unknown"
	}
}

// ActionItem is an action paired with its availability for the current state.
type ActionItem struct {
	Action  Action
	Enabled bool
}

// Actions returns the user-selectable actions in display order
// (start, stop, enable, disable), each marked enabled or greyed out based
// on the given state. Unknown/errored states allow the attempt rather than
// guessing.
func Actions(st State) []ActionItem {
	canStart, canStop := true, true
	switch st.ActiveState {
	case "active", "activating":
		canStart = false
	case "deactivating":
		canStart, canStop = false, false
	case "inactive", "failed":
		canStop = false
	}
	return []ActionItem{
		{ActionStart, canStart},
		{ActionStop, canStop},
		{ActionEnable, st.UnitFileState != "enabled"},
		{ActionDisable, st.UnitFileState != "disabled"},
		// The journal and the unit file are always available, regardless of
		// runtime state knowledge.
		{ActionJournal, true},
		{ActionEdit, true},
	}
}

// Manager is the interface the UI uses to interact with systemd. The UI
// layer must not shell out to systemctl itself.
type Manager interface {
	// Discover returns all *.service unit files in the user unit directory,
	// sorted by name.
	Discover() ([]Service, error)
	// State returns the current runtime state of a service.
	State(ctx context.Context, svc Service) (State, error)
	// Run performs an action on a service.
	Run(ctx context.Context, act Action, svc Service) error
	// Journal attaches the current terminal to the unit's journal
	// (`journalctl --user -u <unit> --follow`) and blocks until the
	// command exits. The caller is responsible for releasing and
	// restoring the terminal around this call.
	Journal(ctx context.Context, svc Service) error
	// Edit opens the unit file in $EDITOR (falling back to vi) with the
	// terminal attached and blocks until the editor exits. If the file
	// changed, `systemctl --user daemon-reload` is run; the first return
	// value reports whether a reload happened. The caller is responsible
	// for releasing and restoring the terminal around this call.
	Edit(ctx context.Context, svc Service) (reloaded bool, err error)
}

// Filter returns the services whose name matches the query using FuzzyMatch,
// preserving order. An empty query returns all services.
func Filter(services []Service, query string) []Service {
	out := make([]Service, 0, len(services))
	for _, s := range services {
		if FuzzyMatch(query, s.Name) {
			out = append(out, s)
		}
	}
	return out
}

// SortByName sorts services alphabetically by file name.
func SortByName(services []Service) {
	sort.Slice(services, func(i, j int) bool { return services[i].Name < services[j].Name })
}
