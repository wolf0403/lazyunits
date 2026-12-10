# lazyunits

A terminal UI for managing **systemd user services** found under
`~/.config/systemd/user` — no more memorizing unit names.

Inspired by macOS Finder's multi-column view: pick a service on the left,
see its status and actions on the right.

## Features

- 📂 **Auto-discovery** — lists all `*.service` units in your user unit directory
- 🔍 **Fuzzy filter** — start typing to narrow the list; case-insensitive,
  token-prefix matching (`gmor` or `gomo` → `good-morning`)
- 📊 **Live status** — description and `systemctl --user status` output for
  the selected service
- ⚡ **Actions** — `start` / `stop` / `enable` / `disable`, automatically
  greyed out when the service is already in that state
- 📜 **Journal** — jump into `journalctl --user -u <unit> --follow` without
  leaving the app (`q` to return)
- ✏️ **Edit unit file** — opens the unit in `$EDITOR`; if you save changes,
  `systemctl --user daemon-reload` runs automatically

## Requirements

- Linux with a running systemd user manager (`systemctl --user`)
- [Go](https://go.dev) 1.27+ to build
- An `$EDITOR` for the edit action (falls back to `vi`)

## Build & Run

```bash
make build   # produces ./lazyunits
make run     # build and launch the TUI
```

Or without make:

```bash
go build -o lazyunits . && ./lazyunits
```

## Usage

| Key | Action |
|-----|--------|
| `↑` / `↓` | Move through services (wraps around) |
| *any printable key* | Start typing to filter the list |
| `Enter` / `→` | Open the detail column / trigger the selected action |
| `←` / `Esc` | Back to the service list / clear the filter |
| `Backspace` | Edit the filter query |
| `Ctrl+C` | Quit |

### Actions

| Action | Available when |
|--------|----------------|
| `start` | service is not active |
| `stop` | service is active |
| `enable` | unit is not enabled |
| `disable` | unit is not disabled |
| `journal` | always — attaches `journalctl --user -u <unit> --follow` |
| `edit` | always — opens the unit file in `$EDITOR` |

Disabled actions are greyed out and skipped by navigation. The selected
action runs only on `Enter`.

## Development

```bash
make test       # unit tests (service layer)
make vet        # go vet
make fmt        # gofmt -w .
make fmt-check  # fail if anything is unformatted
make clean      # remove build artifacts
```

The code is split into two layers that never mix concerns:

- `internal/service` — unit discovery, parsing, `systemctl` wrappers
  (behind a `Manager` interface for testability)
- `internal/tui` — Bubble Tea interface; knows nothing about systemd

See [AGENTS.md](AGENTS.md) for the full design spec.

## License

lazyunits is free software: you can redistribute it and/or modify it under
the terms of the **GNU General Public License v2** as published by the Free
Software Foundation. See [LICENSE](LICENSE) for the full text.

SPDX-License-Identifier: GPL-2.0-only