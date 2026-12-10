// SPDX-License-Identifier: GPL-2.0-only

package service

import (
	"bufio"
	"os"
	"strings"
)

// ParseDescription extracts the Description= field from the [Unit] section
// of a systemd unit file at path. It returns an empty string (and nil error)
// if no Description is present.
func ParseDescription(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	inUnit := false
	desc := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			inUnit = line == "[Unit]"
			continue
		}
		if inUnit && strings.HasPrefix(line, "Description=") {
			desc = unquoteSystemdValue(strings.TrimSpace(strings.TrimPrefix(line, "Description=")))
		}
	}
	return desc, sc.Err()
}

func unquoteSystemdValue(v string) string {
	if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
		return v[1 : len(v)-1]
	}
	return v
}
