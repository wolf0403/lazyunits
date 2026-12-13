// SPDX-License-Identifier: GPL-2.0-only

package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseDescription(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := write("a.service", `# comment
[Unit]
# inline comment
Description=Good Morning Service
After=network.target

[Service]
ExecStart=/bin/true
`)
	desc, err := ParseDescription(p)
	if err != nil {
		t.Fatal(err)
	}
	if desc != "Good Morning Service" {
		t.Errorf("desc = %q", desc)
	}

	// Quoted value.
	p = write("b.service", "[Unit]\nDescription=\"Quoted Desc\"\n")
	if desc, err = ParseDescription(p); err != nil || desc != "Quoted Desc" {
		t.Errorf("quoted: desc = %q, err = %v", desc, err)
	}

	// No [Unit] section: Description elsewhere must be ignored.
	p = write("c.service", "[Service]\nDescription=wrong section\n")
	if desc, err = ParseDescription(p); err != nil || desc != "" {
		t.Errorf("wrong section: desc = %q, err = %v", desc, err)
	}

	// Missing file.
	if _, err = ParseDescription(filepath.Join(dir, "missing.service")); err == nil {
		t.Error("expected error for missing file")
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	for name, desc := range map[string]string{
		"zebra.service":  "Z service",
		"alpha.service":  "A service",
		"timer.service":  "not a service listing",
		"readme.txt":     "ignore",
		"broken.service": "no description here",
	} {
		content := "[Unit]\nDescription=" + desc + "\n[Service]\nExecStart=/bin/true\n"
		if name == "broken.service" {
			content = "[Service]\nExecStart=/bin/true\n"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub.target.wants"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub.target.wants", "nested.service"), []byte("[Unit]\nDescription=nested\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewSystemdManager(fakeRunner{fn: func([]string) ([]byte, error) { return nil, nil }}, dir)
	svcs, err := mgr.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// Only top-level *.service files, sorted, descriptions best-effort.
	var names []string
	for _, s := range svcs {
		names = append(names, s.Name)
	}
	want := []string{"alpha.service", "broken.service", "timer.service", "zebra.service"}
	if len(names) != len(want) {
		t.Fatalf("discovered %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("names[%d] = %q, want %q", i, names[i], want[i])
		}
	}
	if svcs[0].Description != "A service" {
		t.Errorf("alpha description = %q", svcs[0].Description)
	}
	if svcs[1].Description != "" {
		t.Errorf("broken description = %q, want empty", svcs[1].Description)
	}
}
