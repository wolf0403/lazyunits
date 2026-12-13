// SPDX-License-Identifier: GPL-2.0-only

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	showOut := "ActiveState=active\nSubState=running\nUnitFileState=enabled\nDescription=Foo\n"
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
	if st.ActiveState != "active" || st.SubState != "running" || st.UnitFileState != "enabled" || st.Description != "Foo" {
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

func TestDiscoverTransient(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.service"), []byte("[Unit]\nDescription=Local\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zebra.service"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := fakeRunner{fn: func(args []string) ([]byte, error) {
		want := []string{"--user", "list-unit-files", "--type=service", "--state=transient", "--no-legend", "--no-pager", "--full"}
		if !slices.Equal(args, want) {
			t.Fatalf("args = %v, want %v", args, want)
		}
		return []byte("local.service transient -\nhc.service transient -\nhc.service transient -\nignore.scope transient -\nother.service enabled -\n"), nil
	}}
	got, err := NewSystemdManager(r, dir).Discover(context.Background())
	want := []Service{
		{Name: "zebra.service", Path: filepath.Join(dir, "zebra.service")},
		{Name: "hc.service", Transient: true},
		{Name: "local.service", Path: filepath.Join(dir, "local.service"), Description: "Local", Transient: true},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Discover = %v, %v; want %v", got, err, want)
	}
	got, err = NewSystemdManager(r, filepath.Join(dir, "missing")).Discover(context.Background())
	if err != nil || len(got) != 2 {
		t.Fatalf("Discover with no local directory = %v, %v", got, err)
	}
}

func TestDiscoverRuntimeFailureKeepsLocalUnits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "local.service"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("no user manager")
	r := fakeRunner{fn: func([]string) ([]byte, error) { return nil, failure }}
	got, err := NewSystemdManager(r, dir).Discover(context.Background())
	if !errors.Is(err, failure) || len(got) != 1 || got[0].Name != "local.service" {
		t.Fatalf("Discover = %v, %v", got, err)
	}
}

func TestShow(t *testing.T) {
	svc := Service{Name: "hc.service"}
	for _, failure := range []error{nil, errors.New("unit no longer exists")} {
		body := "# /run/user/1000/systemd/transient/hc.service\n[Service]\nExecStart=/bin/true\n"
		r := fakeRunner{fn: func(args []string) ([]byte, error) {
			want := []string{"--user", "cat", "--no-pager", "--", svc.Name}
			if !slices.Equal(args, want) {
				t.Fatalf("args = %v, want %v", args, want)
			}
			return []byte(body), failure
		}}
		got, err := NewSystemdManager(r, ".").Show(context.Background(), svc)
		if !errors.Is(err, failure) || (failure == nil && got != body) || (failure != nil && got != "") {
			t.Errorf("Show = %q, %v; command error = %v", got, err, failure)
		}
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
			name: "transient cannot be enabled or disabled",
			st:   State{ActiveState: "active", UnitFileState: "transient"},
			want: map[Action]bool{ActionStart: false, ActionStop: true, ActionEnable: false, ActionDisable: false},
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
	return act == ActionJournal || act == ActionShow
}
