// SPDX-License-Identifier: GPL-2.0-only

package service

import "testing"

func TestFuzzyMatch(t *testing.T) {
	tests := []struct {
		query, name string
		want        bool
	}{
		// Spec examples.
		{"gmor", "good-morning.service", true},
		{"gomo", "good-morning.service", true},
		// Empty query matches everything.
		{"", "anything.service", true},
		// Case-insensitivity.
		{"GMOR", "good-morning.service", true},
		{"GoMo", "Good-Morning.service", true},
		// Single-token names: prefix match.
		{"gufo", "gufo.service", true},
		{"guf", "gufo.service", true},
		{"g", "gufo.service", true},
		{"u", "gufo.service", false}, // must anchor at token start
		// Underscore-separated tokens; parts match tokens in order.
		{"hd", "hermes_dashboard.service", true},
		{"hm", "hermes_dashboard.service", false},
		// A part may match the prefix of a later token (earlier tokens skippable).
		{"mor", "good-morning.service", true},
		{"morning", "good-morning.service", true},
		// Three tokens, two-part query.
		{"lt", "linode-tunnel.service", true},
		{"ltu", "linode-tunnel.service", true},
		// Query longer than token count cannot match (parts must map to
		// successive tokens).
		{"gmm", "good-morning.service", false},
		// Strict token-prefix matching: generic subsequence must NOT match.
		{"moring", "good-morning.service", false},
		{"xyz", "good-morning.service", false},
		{"godmor", "good-morning.service", false}, // parts must each be prefixes
		// Partial query must not match a later token only.
		{"ng", "good-morning.service", false},
	}
	for _, tt := range tests {
		if got := FuzzyMatch(tt.query, tt.name); got != tt.want {
			t.Errorf("FuzzyMatch(%q, %q) = %v, want %v", tt.query, tt.name, got, tt.want)
		}
	}
}

func TestFilter(t *testing.T) {
	svcs := []Service{
		{Name: "good-morning.service"},
		{Name: "gufo.service"},
		{Name: "hermes-dashboard.service"},
	}
	got := Filter(svcs, "gm")
	if len(got) != 1 || got[0].Name != "good-morning.service" {
		t.Fatalf("Filter(gm) = %+v, want only good-morning.service", got)
	}
	if all := Filter(svcs, ""); len(all) != 3 {
		t.Fatalf("Filter(empty) = %+v, want all 3", all)
	}
}
