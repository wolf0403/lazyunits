// SPDX-License-Identifier: GPL-2.0-only

package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Runner executes an external command and returns its stdout.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// ExecRunner runs commands via os/exec, returning stdout and any error
// (including non-zero exit status; callers decide whether output is still
// usable, which is common for `systemctl status` on inactive units). The
// command's stderr is appended to returned errors for actionable messages.
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			err = fmt.Errorf("%w: %s", err, msg)
		}
	}
	return out, err
}

// SystemdManager is a Manager that talks to systemd via `systemctl --user`.
type SystemdManager struct {
	runner Runner
	dir    string
}

// NewSystemdManager returns a Manager reading unit files from dir and
// controlling services through runner.
func NewSystemdManager(runner Runner, dir string) *SystemdManager {
	return &SystemdManager{runner: runner, dir: dir}
}

// UserUnitDir returns the systemd user unit directory
// ($XDG_CONFIG_HOME/systemd/user, defaulting to ~/.config/systemd/user).
func UserUnitDir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user"), nil
}

// Discover merges top-level local service files with transient user services.
func (m *SystemdManager) Discover(ctx context.Context) ([]Service, error) {
	entries, dirErr := os.ReadDir(m.dir)
	if errors.Is(dirErr, os.ErrNotExist) {
		dirErr = nil
	} else if dirErr != nil {
		dirErr = fmt.Errorf("reading unit directory %s: %w", m.dir, dirErr)
	}
	var out []Service
	index := make(map[string]int)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".service") {
			continue
		}
		p := filepath.Join(m.dir, e.Name())
		desc, _ := ParseDescription(p)
		index[e.Name()] = len(out)
		out = append(out, Service{Name: e.Name(), Path: p, Description: desc})
	}

	data, runtimeErr := m.runner.Run(ctx, "systemctl", "--user", "list-unit-files",
		"--type=service", "--state=transient", "--no-legend", "--no-pager", "--full")
	if runtimeErr != nil {
		runtimeErr = fmt.Errorf("listing transient user services: %w", runtimeErr)
	} else {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[1] != "transient" ||
				!strings.HasSuffix(fields[0], ".service") {
				continue
			}
			name := fields[0]
			if i, ok := index[name]; ok {
				out[i].Transient = true
				continue
			}
			index[name] = len(out)
			out = append(out, Service{Name: name, Transient: true})
		}
	}
	sortServices(out)
	return out, errors.Join(dirErr, runtimeErr)
}

// State queries the service's active state, unit-file state and status text.
func (m *SystemdManager) State(ctx context.Context, svc Service) (State, error) {
	out, err := m.runner.Run(ctx, "systemctl", "--user", "show", "--no-pager", svc.Name,
		"--property=ActiveState", "--property=SubState", "--property=UnitFileState", "--property=Description")
	props := parseProperties(string(out))
	if len(props) == 0 {
		// No usable output: report failure regardless of exit status.
		if err == nil {
			err = fmt.Errorf("no state reported for %s", svc.Name)
		}
		return State{Err: err}, err
	}
	st := State{
		ActiveState:   props["ActiveState"],
		SubState:      props["SubState"],
		UnitFileState: props["UnitFileState"],
		Description:   props["Description"],
	}
	// Best effort: status text for display; a failure here does not fail State.
	if sout, _ := m.runner.Run(ctx, "systemctl", "--user", "status", "--no-pager", "--full", svc.Name); len(sout) > 0 {
		st.StatusText = StripANSI(string(sout))
	}
	return st, nil
}

// Run performs a systemctl action on the service.
func (m *SystemdManager) Run(ctx context.Context, act Action, svc Service) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("systemctl %s %s: %w", act, svc.Name, err)
	}
	_, err := m.runner.Run(ctx, "systemctl", "--user", act.String(), svc.Name)
	if err != nil {
		return fmt.Errorf("systemctl %s %s: %w", act, svc.Name, err)
	}
	return nil
}

// Journal runs journalctl --user -u <unit> --follow attached to the
// current terminal. The caller must have released the terminal (e.g. via
// bubbletea's Program.ReleaseTerminal) before calling, and must restore it
// afterwards.
func (m *SystemdManager) Journal(ctx context.Context, svc Service) error {
	cmd := exec.CommandContext(ctx, "journalctl", "--user", "-u", svc.Name, "--follow")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil // journalctl exited non-zero (e.g. interrupted); not a failure
		}
		return fmt.Errorf("journalctl %s: %w", svc.Name, err)
	}
	return nil
}

// Show returns the backing unit file and any drop-ins without editing them.
func (m *SystemdManager) Show(ctx context.Context, svc Service) (string, error) {
	out, err := m.runner.Run(ctx, "systemctl", "--user", "cat", "--no-pager", "--", svc.Name)
	if err != nil {
		return "", fmt.Errorf("showing %s: %w", svc.Name, err)
	}
	return string(out), nil
}

// parseProperties parses systemd's Key=Value show output.
func parseProperties(out string) map[string]string {
	props := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && k != "" {
			props[k] = v
		}
	}
	return props
}

var ansiRE = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]|\\x1b\\][^\x07]*\x07|\x1b[@-_]")

// StripANSI removes ANSI escape sequences from text.
func StripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}
