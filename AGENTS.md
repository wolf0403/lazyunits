# AGENTS.md — lazyunits

## Project Overview

**lazyunits** is a TUI (Terminal User Interface) application written in Go for managing systemd service units located in the user directory (`~/.config/systemd/user`).

It provides a macOS Finder-style multi-column list interface for discovering, inspecting, and controlling user-level systemd services without leaving the terminal.

## Goal

1. Scan `~/.config/systemd/user` for systemd unit files.
2. List all discovered services in a selectable TUI.
3. Show details and allow the user to perform common service actions.

## UI Design

The interface is a **multi-column list**, similar to macOS Finder's column view:

### Column 1 — Service List

- Auto-loaded list of all systemd services found under `~/.config/systemd/user`.
- Navigation with **Up** / **Down** arrow keys, wrapping around at both ends.
- Selection in the first column opens/expands details in subsequent columns.
- **Filtering / search:**
  - When the user starts typing, a floating input box (similar to tmux "float" panels) appears at the top of the list, showing the characters typed so far; it pushes the services list down rather than overlaying it.
  - The list is filtered live: matching services are shown, non-matching services are hidden.
  - Matching is **fuzzy, case-insensitive, token-prefix based** — each `-`/`_`/space-separated token of a service name may match a prefix of the query's tokens. Example: `gmor` or `gomo` both match `good-morning` (`g`ood + `mor`ning).
  - Up/Down arrows navigate the filtered list; Backspace edits the query; Esc (or clearing the input) hides the float and restores the full list.

### Column 2 — Service Detail & Actions

At the top of the second column:

- **Description**: The `Description=` field from the unit file.
- **Status**: The current service status, as reported by `systemctl --user status <service>`.

Below the details, a list of user-selectable actions:

- `start`
- `stop`
- `enable`
- `disable`
- `journal` — suspends the TUI (terminal released), runs
  `journalctl --user -u <unit> --follow` in the foreground attached to the
  terminal, and restores the TUI when that process exits. Always enabled,
  even when the service state is unknown.
- `edit` — like `journal`: suspends the TUI and opens the unit file in
  `${EDITOR}` (falling back to `vi`) in the foreground. When the editor
  exits, the file content is compared with its pre-edit content; if it
  changed, `systemctl --user daemon-reload` is run and the status bar
  reports it. Always enabled.

### Action Availability

Actions are **greyed out** (disabled, not selectable) when the service is already in that state:

| Action    | Greyed out when                              |
|-----------|----------------------------------------------|
| `start`   | Service is already active / running          |
| `stop`    | Service is already inactive / stopped        |
| `enable`  | Service is already enabled                   |
| `disable` | Service is already disabled                  |

A disabled action cannot be selected with the arrow keys or activated. Up/Down navigation over actions wraps around and skips disabled ones. Disabled actions are rendered greyed out only (no extra markers). The selected action is triggered only by the Enter key (not the right arrow).

## Technical Stack

- **Language**: Go
- **TUI framework**: Prefer a well-maintained Go TUI library (e.g., Bubble Tea / lipgloss, or tcell) unless otherwise specified.
- **systemd interaction**: Shell out to `systemctl --user` or use a Go library that wraps systemd/dbus. Prefer direct use of `systemctl --user` commands for simplicity and reliability.
- **Target environment**: Linux with systemd and an accessible systemd user
  manager (per-user `systemd --user` instance / session D-Bus). No specific
  systemd version is required beyond `systemctl --user show --property=…`
  and `is-enabled`-style state reporting (any systemd ≥ v236 is fine, as
  those properties have existed far longer). Unit files are read directly
  from the user unit directory; no root is ever needed.

## Expected Commands

- Discover unit files:
  - Read `~/.config/systemd/user/*.service` (and potentially `*.wants/`, `*.target.wants/`).
- Parse unit file metadata:
  - `Description=` from the `[Unit]` section.
- Query service status:
  - `systemctl --user status <service>` (parse active state, sub-state, etc.)
- Query enabled state:
  - `systemctl --user is-enabled <service>`
- Perform actions:
  - `systemctl --user start <service>`
  - `systemctl --user stop <service>`
  - `systemctl --user enable <service>`
  - `systemctl --user disable <service>`
- Journal (terminal-attaching, no timeout):
  - `journalctl --user -u <service> --follow`
- Edit unit file (terminal-attaching, no timeout):
  - `${EDITOR} <unit file path>` (fallback `vi`)
  - `systemctl --user daemon-reload` if the file content changed

## Repository Layout

Go module: `github.com/ryangao/lazyunits` (Go 1.27, Bubble Tea + lipgloss).

```
main.go                     entry point; wires service.Manager into the TUI
internal/service/           service handling (no UI logic)
  service.go                types, Manager interface, action availability
  fuzzy.go                  token-prefix fuzzy matching
  unit.go                   unit file Description= parsing
  systemd.go                systemctl --user wrappers (behind Runner interface)
internal/tui/               Bubble Tea UI (no systemctl knowledge)
  model.go                  update/key handling, async state loading
  view.go                   multi-column rendering, floating filter box
```

Build & run (see `Makefile`):

```bash
make build   # compile ./lazyunits
make test    # unit tests (service layer only)
make run     # build and run the TUI
make vet fmt fmt-check clean
```

Tests (`go test ./...`) cover the service layer only: fuzzy matching, unit
parsing, discovery, state parsing via a fake runner, and action availability.

## Conventions

- Keep the code idiomatic Go.
- Use `context.Context` for cancellable operations where appropriate.
- **Modular structure**: service handling code (discovery, unit-file parsing, status queries, actions) must be strictly separate from TUI interaction logic. The TUI layer talks to a service-handling interface only and contains no systemd/`systemctl` knowledge.
- **Testing**: keep unit tests minimal; focus them on the service-handling code (unit-file parsing, fuzzy matching, action-availability logic). Do not write tests for TUI interaction code.
- Document any assumptions about systemd versions or user-session requirements in this file.

## Scope (Explicitly Excluded)

- Only `*.service` unit files are managed; ignore `.timer`, `.socket`, and other unit types for now.
- No batch actions — operate on one service at a time.
- `daemon-reload` is only ever triggered automatically after the `edit`
  action changes a unit file; there is no manual daemon-reload action.

## Open Questions / Future Considerations

- Should it support editing unit files from within the TUI?
- How should permission errors or missing user-session environment be handled?