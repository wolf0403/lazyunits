// SPDX-License-Identifier: GPL-2.0-only

// Package service handles discovery, inspection and control of systemd
// user service units. It contains no UI logic.
package service

import (
	"context"
	"sort"
	"strings"
)

// Service is a discovered systemd user service unit.
type Service struct {
	// Name is the unit file name, e.g. "gufo.service".
	Name string
	// Path is the absolute path of a local unit file, if discovered on disk.
	Path string
	// Description is the Description= field from the [Unit] section
	// (empty if not present or the file could not be read).
	Description string
	// Transient reports whether the user manager lists this as a transient unit.
	Transient bool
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
	// Description is the description reported by the user manager.
	Description string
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
	// ActionShow displays the unit contents without editing.
	ActionShow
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
	case ActionShow:
		return "show"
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
		{ActionEnable, st.UnitFileState != "enabled" && st.UnitFileState != "transient"},
		{ActionDisable, st.UnitFileState != "disabled" && st.UnitFileState != "transient"},
		// The journal and the unit file are always available, regardless of
		// runtime state knowledge.
		{ActionJournal, true},
		{ActionShow, true},
	}
}

// Manager is the interface the UI uses to interact with systemd. The UI
// layer must not shell out to systemctl itself.
type Manager interface {
	// Discover returns local services followed by transient services, each sorted by name.
	// An error may accompany partial results.
	Discover(ctx context.Context) ([]Service, error)
	// State returns the current runtime state of a service.
	State(ctx context.Context, svc Service) (State, error)
	// Run performs an action on a service.
	Run(ctx context.Context, act Action, svc Service) error
	// Journal attaches the current terminal to the unit's journal
	// (`journalctl --user -u <unit> --follow`) and blocks until the
	// command exits. The caller is responsible for releasing and
	// restoring the terminal around this call.
	Journal(ctx context.Context, svc Service) error
	// Show returns the unit contents for read-only display.
	Show(ctx context.Context, svc Service) (string, error)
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

// sortServices puts transient services last and sorts each group by name.
func sortServices(services []Service) {
	sort.Slice(services, func(i, j int) bool {
		if services[i].Transient != services[j].Transient {
			return !services[i].Transient
		}
		return services[i].Name < services[j].Name
	})
}
