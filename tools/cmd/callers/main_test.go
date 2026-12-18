package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	facilityDoc    = "contracts/http/facility.openapi.yaml"
	facilityServer = "backend/internal/facility/internal/adapter/http/oapi-codegen.yaml"
	facilityList   = "backend/internal/facility/internal/adapter/http/callers.gen.go"
	facilityClient = "backend/internal/reservation/internal/adapter/facility/oapi-codegen.yaml"
	clientsModule  = "frontend/src/lib/api/server/clients.ts"
	facilityOps    = "frontend/src/lib/api/facility.operations.yaml"
)

// document is an API document whose x-callers holds the names, with the
// operations listRooms and getRoom.
func document(names ...string) string {
	return "openapi: 3.1.0\nx-callers: [" + strings.Join(names, ", ") + "]\n" +
		"paths:\n  /rooms:\n    get:\n      operationId: listRooms\n" +
		"  /rooms/{roomId}:\n    get:\n      operationId: getRoom\n"
}

// repository writes the files into a new directory: Facility, whose
// document names the callers, Reservation with a client of getRoom, and the
// frontend, which lists listRooms and getRoom, and imports their types.
func repository(t *testing.T, callers ...string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, facilityDoc, document(callers...))
	write(t, dir, facilityServer, "package: http\noutput: api.gen.go\n")
	write(t, dir, facilityClient, "package: facility\noutput: client.gen.go\noutput-options:\n  include-operation-ids: [getRoom]\n")
	write(t, dir, facilityOps, "include-operation-ids:\n  - listRooms\n  - getRoom\n")
	write(t, dir, clientsModule, "import type { paths } from \"../facility.gen\";\n")
	return dir
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRun(t *testing.T) {
	good := repository(t, "web", "reservation")
	unknown := repository(t, "web", "billing")
	unnamed := repository(t, "web")
	unlisted := repository(t, "web", "reservation")
	write(t, unlisted, facilityClient, "package: facility\noutput: client.gen.go\noutput-options:\n  include-operation-ids: [getRooms]\n")
	unreadable := repository(t, "web", "reservation")
	write(t, unreadable, facilityOps, "include-operation-ids: [\n")
	generated := repository(t, "web", "reservation")
	if code := run([]string{"-root", generated, "gen"}, &bytes.Buffer{}, &bytes.Buffer{}); code != exitOK {
		t.Fatalf("gen exited with %d", code)
	}
	tests := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"lint of good lists", []string{"-root", good, "lint"}, exitOK, "", ""},
		{"lint of a name that is no context", []string{"-root", unknown, "lint"}, exitFindings, facilityDoc + ":2: [callers/unknown]", ""},
		{"clients that agree", []string{"-root", good, "clients"}, exitOK, "", ""},
		{"a client that is not named", []string{"-root", unnamed, "clients"}, exitFindings, facilityClient + ":1: [callers/not-named]", ""},
		{"a list of an operation that is not there", []string{"-root", unlisted, "clients"}, exitFindings, facilityClient + ":4: [callers/unknown-operation]", ""},
		{
			"the operations that the clients list", []string{"-root", good, "operations"}, exitOK,
			"reservation facility getRoom\nweb facility listRooms\nweb facility getRoom\n", "",
		},
		{"no operations of a list that cannot be read", []string{"-root", unreadable, "operations"}, exitOK, "reservation facility getRoom\n", ""},
		{"the operations of a root that does not exist", []string{"-root", filepath.Join(good, "nothing"), "operations"}, exitError, "", "callers: operations:"},
		{"a list that gen did not write", []string{"-root", good, "gen-check"}, exitFindings, facilityDoc + ":1: [gen/missing]", ""},
		{"the list that gen wrote", []string{"-root", generated, "gen-check"}, exitOK, "", ""},
		{"gen from a wrong list", []string{"-root", unknown, "gen"}, exitFindings, "[callers/unknown]", ""},
		{"no command", []string{"-root", good}, exitError, "", `unknown command ""`},
		{"an unknown command", []string{"-root", good, "check"}, exitError, "", `unknown command "check"`},
		{"an unknown flag", []string{"-base", good, "lint"}, exitError, "", "flag provided but not defined"},
		{"help", []string{"-h"}, exitOK, "", "usage: callers"},
		{"a root that does not exist", []string{"-root", filepath.Join(good, "nothing"), "lint"}, exitError, "", "callers: lint:"},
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
	if _, err := os.Stat(filepath.Join(generated, filepath.FromSlash(facilityList))); err != nil {
		t.Errorf("gen wrote no list: %v", err)
	}
}
