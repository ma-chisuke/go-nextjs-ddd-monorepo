package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const theMap = "docs/generated/edges.md"

// repository writes a client of Facility in Reservation, which lists
// getRoom, into a new directory.
func repository(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	client := filepath.Join(dir, "backend", "internal", "reservation", "internal", "adapter", "facility", "oapi-codegen.yaml")
	if err := os.MkdirAll(filepath.Dir(client), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(client, []byte("output-options:\n  include-operation-ids: [getRoom]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRun(t *testing.T) {
	good := repository(t)
	generated := repository(t)
	if code := run([]string{"-root", generated, "gen"}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("gen exited with %d", code)
	}
	blocked := repository(t)
	if err := os.WriteFile(filepath.Join(blocked, "docs"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"a map that gen did not write", []string{"-root", good, "gen-check"}, exitFindings, theMap + ":1: [gen/missing]", ""},
		{"the map that gen wrote", []string{"-root", generated, "gen-check"}, exitOK, "", ""},
		{"gen where the map cannot go", []string{"-root", blocked, "gen"}, exitError, "", "edges: gen:"},
		{"no command", []string{"-root", good}, exitError, "", `unknown command ""`},
		{"an unknown command", []string{"-root", good, "lint"}, exitError, "", `unknown command "lint"`},
		{"an unknown flag", []string{"-base", good, "gen"}, exitError, "", "flag provided but not defined"},
		{"help", []string{"-h"}, exitOK, "", "usage: edges"},
		{"a root that does not exist", []string{"-root", filepath.Join(good, "nothing"), "gen-check"}, exitError, "", "edges: gen-check:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit status %d, want %d; stdout %q; stderr %q", code, tt.wantCode, stdout.String(), stderr.String())
			}
			if tt.wantOut == "" && stdout.Len() > 0 {
				t.Errorf("stdout %q, want nothing", stdout.String())
			}
			if !strings.Contains(stdout.String(), tt.wantOut) {
				t.Errorf("stdout %q, want it to hold %q", stdout.String(), tt.wantOut)
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Errorf("stderr %q, want it to hold %q", stderr.String(), tt.wantErr)
			}
		})
	}
	written, err := fs.ReadFile(os.DirFS(generated), theMap)
	if err != nil || !strings.Contains(string(written), "| reservation | facility | `getRoom` |") {
		t.Errorf("gen wrote %q, %v; want the call of getRoom", written, err)
	}
}
