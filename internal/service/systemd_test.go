// SPDX-License-Identifier: GPL-2.0-only

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRunner is a test double for Runner.
type fakeRunner struct {
	fn func(args []string) ([]byte, error)
}

func (f fakeRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	return f.fn(args)
}

func TestStateParsing(t *testing.T) {
	showOut := "ActiveState=active\nSubState=running\nUnitFileState=enabled\n"
	statusOut := "\x1b[0;32m●\x1b[0m foo.service - Foo\n     Active: active (running)\n"
	r := fakeRunner{fn: func(args []string) ([]byte, error) {
		switch args[1] { // systemctl --user <verb> foo.service ...
		case "show":
			return []byte(showOut), nil
		case "status":
			return []byte(statusOut), nil
		}
		return nil, errors.New("unexpected call")
	}}
	mgr := NewSystemdManager(r, ".")

	st, err := mgr.State(context.Background(), Service{Name: "foo.service"})
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveState != "active" || st.SubState != "running" || st.UnitFileState != "enabled" {
		t.Errorf("unexpected state: %+v", st)
	}
	if st.StatusText != "● foo.service - Foo\n     Active: active (running)\n" {
		t.Errorf("status text not ANSI-stripped: %q", st.StatusText)
	}
}

func TestStateNonZeroExitStillParsed(t *testing.T) {
	// `systemctl status` exits non-zero for inactive units; show still works.
	r := fakeRunner{fn: func(args []string) ([]byte, error) {
		if args[1] == "show" {
			return []byte("ActiveState=inactive\nSubState=dead\nUnitFileState=disabled\n"), nil
		}
		return []byte("○ foo.service\n     Active: inactive (dead)\n"), errors.New("exit status 3")
	}}
	mgr := NewSystemdManager(r, ".")
	st, err := mgr.State(context.Background(), Service{Name: "foo.service"})
	if err != nil {
		t.Fatal(err)
	}
	if st.ActiveState != "inactive" {
		t.Errorf("state = %+v", st)
	}
}

func TestStateNoOutput(t *testing.T) {
	r := fakeRunner{fn: func(args []string) ([]byte, error) {
		return nil, errors.New("exit status 1")
	}}
	mgr := NewSystemdManager(r, ".")
	st, err := mgr.State(context.Background(), Service{Name: "foo.service"})
	if err == nil {
		t.Fatal("expected error")
	}
	if st.Err == nil {
		t.Error("state should carry Err")
	}
}

func TestEditNoChange(t *testing.T) {
	dir := t.TempDir()
	unit := filepath.Join(dir, "foo.service")
	os.WriteFile(unit, []byte("[Unit]\nDescription=Foo\n"), 0o644)

	// Editor that changes nothing.
	script := filepath.Join(dir, "noop-editor.sh")
	os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("EDITOR", script)

	var called []string
	mgr := NewSystemdManager(fakeRunner{fn: func(args []string) ([]byte, error) {
		called = args
		return nil, nil
	}}, dir)

	reloaded, err := mgr.Edit(context.Background(), Service{Name: "foo.service", Path: unit})
	if err != nil {
		t.Fatal(err)
	}
	if reloaded {
		t.Error("expected no reload when file unchanged")
	}
	if len(called) != 0 {
		t.Errorf("runner should not be called, got %v", called)
	}
}

func TestEditChangeTriggersDaemonReload(t *testing.T) {
	dir := t.TempDir()
	unit := filepath.Join(dir, "foo.service")
	os.WriteFile(unit, []byte("[Unit]\nDescription=Foo\n"), 0o644)

	// Editor that appends a line.
	script := filepath.Join(dir, "editing-editor.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho '[Service]' >> \"$1\"\n"), 0o755)
	t.Setenv("EDITOR", script)

	var called []string
	mgr := NewSystemdManager(fakeRunner{fn: func(args []string) ([]byte, error) {
		called = args
		return nil, nil
	}}, dir)

	reloaded, err := mgr.Edit(context.Background(), Service{Name: "foo.service", Path: unit})
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded {
		t.Fatal("expected reload after change")
	}
	if len(called) != 2 || called[0] != "--user" || called[1] != "daemon-reload" {
		t.Errorf("runner args = %v, want [--user daemon-reload]", called)
	}
	data, _ := os.ReadFile(unit)
	if !strings.Contains(string(data), "[Service]") {
		t.Errorf("unit file not edited: %q", data)
	}
}

func TestEditMissingEditorBinary(t *testing.T) {
	dir := t.TempDir()
	unit := filepath.Join(dir, "foo.service")
	os.WriteFile(unit, []byte("[Unit]\nDescription=Foo\n"), 0o644)
	t.Setenv("EDITOR", "/nonexistent/editor-binary-xyz")

	mgr := NewSystemdManager(fakeRunner{fn: func(args []string) ([]byte, error) {
		return nil, nil
	}}, dir)

	if _, err := mgr.Edit(context.Background(), Service{Name: "foo.service", Path: unit}); err == nil {
		t.Fatal("expected error for missing editor binary")
	}
}

func TestRunAction(t *testing.T) {
	var got []string
	r := fakeRunner{fn: func(args []string) ([]byte, error) {
		got = args
		if args[1] == "start" && args[2] == "missing.service" {
			return []byte("Failed to start missing.service: Unit not found."), errors.New("exit status 1")
		}
		return nil, nil
	}}
	mgr := NewSystemdManager(r, ".")

	if err := mgr.Run(context.Background(), ActionStop, Service{Name: "foo.service"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[1] != "stop" || got[2] != "foo.service" {
		t.Errorf("args = %v", got)
	}

	err := mgr.Run(context.Background(), ActionStart, Service{Name: "missing.service"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestActionsAvailability(t *testing.T) {
	tests := []struct {
		name string
		st   State
		want map[Action]bool // action -> enabled
	}{
		{
			name: "running+enabled",
			st:   State{ActiveState: "active", SubState: "running", UnitFileState: "enabled"},
			want: map[Action]bool{ActionStart: false, ActionStop: true, ActionEnable: false, ActionDisable: true},
		},
		{
			name: "stopped+disabled",
			st:   State{ActiveState: "inactive", SubState: "dead", UnitFileState: "disabled"},
			want: map[Action]bool{ActionStart: true, ActionStop: false, ActionEnable: true, ActionDisable: false},
		},
		{
			name: "failed",
			st:   State{ActiveState: "failed", UnitFileState: "enabled"},
			want: map[Action]bool{ActionStart: true, ActionStop: false, ActionEnable: false, ActionDisable: true},
		},
		{
			name: "unknown state allows attempts",
			st:   State{},
			want: map[Action]bool{ActionStart: true, ActionStop: true, ActionEnable: true, ActionDisable: true},
		},
		{
			name: "activating cannot start, can stop",
			st:   State{ActiveState: "activating", UnitFileState: "enabled"},
			want: map[Action]bool{ActionStart: false, ActionStop: true, ActionEnable: false, ActionDisable: true},
		},
	}
	for _, tt := range tests {
		items := Actions(tt.st)
		if len(items) != 6 {
			t.Fatalf("%s: got %d items", tt.name, len(items))
		}
		for _, it := range items {
			if alwaysAvailable(it.Action) {
				if !it.Enabled {
					t.Errorf("%s: %v should always be enabled", tt.name, it.Action)
				}
				continue
			}
			if it.Enabled != tt.want[it.Action] {
				t.Errorf("%s: %v enabled = %v, want %v", tt.name, it.Action, it.Enabled, tt.want[it.Action])
			}
		}
	}
}

func alwaysAvailable(act Action) bool {
	return act == ActionJournal || act == ActionEdit
}
