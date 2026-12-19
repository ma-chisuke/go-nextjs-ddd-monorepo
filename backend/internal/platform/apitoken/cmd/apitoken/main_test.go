package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform/apitoken"
)

// command runs the command with the arguments, and returns its exit code,
// what it printed, and what it said on stderr.
func command(args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	code = run(args, &out, &errs)
	return code, out.String(), errs.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// verifier trusts web as an issuer that speaks for people, and reservation
// as a process, with the public keys in dir.
func verifier(t *testing.T, dir, audience string) *apitoken.Verifier {
	t.Helper()
	keys := func(issuer string) map[string]string {
		first, _ := apitoken.PublicKeyVariables(issuer)
		return map[string]string{first: read(t, filepath.Join(dir, issuer+".pub.pem"))}
	}
	env := map[string]string{}
	for _, issuer := range []string{"web", "reservation"} {
		for k, v := range keys(issuer) {
			env[k] = v
		}
	}
	v, err := apitoken.Trust(audience, []string{"web", "reservation"}, apitoken.ReadPublicKeys(func(k string) string { return env[k] }))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestKeysMakesAPairForEachIssuerOnce(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "keys")
	if code, _, errs := command("keys", "-dir", dir, "web", "reservation"); code != 0 {
		t.Fatalf("keys exited with %d: %s", code, errs)
	}
	for _, issuer := range []string{"web", "reservation"} {
		private := filepath.Join(dir, issuer+".pem")
		if _, err := apitoken.ParsePrivateKey(read(t, private)); err != nil {
			t.Errorf("%s: %v", private, err)
		}
		if info, err := os.Stat(private); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s has the mode %v, %v, want 0600", private, info.Mode().Perm(), err)
		}
		public := filepath.Join(dir, issuer+".pub.pem")
		if _, err := apitoken.ParsePublicKey(read(t, public)); err != nil {
			t.Errorf("%s: %v", public, err)
		}
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the directory has the mode %v, %v, want 0700", info.Mode().Perm(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"reservation.pem", "reservation.pub.pem", "web.pem", "web.pub.pem"}; !slices.Equal(names, want) {
		t.Errorf("the directory holds %v, want %v", names, want)
	}

	before := read(t, filepath.Join(dir, "web.pem"))
	if code, _, errs := command("keys", "-dir", dir, "web", "facility"); code != 0 {
		t.Fatalf("keys exited with %d: %s", code, errs)
	}
	if read(t, filepath.Join(dir, "web.pem")) != before {
		t.Error("keys replaced the key of web, which was there")
	}
	if _, err := os.Stat(filepath.Join(dir, "facility.pub.pem")); err != nil {
		t.Errorf("keys made no key of facility: %v", err)
	}
}

func TestKeysRefusesHalfAPair(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if code, _, errs := command("keys", "-dir", dir, "web"); code != 0 {
		t.Fatalf("keys exited with %d: %s", code, errs)
	}
	if err := os.Remove(filepath.Join(dir, "web.pub.pem")); err != nil {
		t.Fatal(err)
	}
	code, _, errs := command("keys", "-dir", dir, "web")
	if code != 1 || !strings.Contains(errs, "one key of the pair of web alone") {
		t.Errorf("keys exited with %d: %s", code, errs)
	}
}

func TestKeysRefusesWhatIsNoIssuer(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"keys", "web"}, 2, "keys needs -dir"},
		{[]string{"keys", "-dir", t.TempDir()}, 2, "keys needs -dir and at least one issuer"},
		{[]string{"keys", "-dir", t.TempDir(), "../web"}, 1, `the issuer "../web"`},
		{[]string{"keys", "-dir", t.TempDir(), "Web"}, 1, `the issuer "Web"`},
	} {
		if code, _, errs := command(tt.args...); code != tt.code || !strings.Contains(errs, tt.want) {
			t.Errorf("%v exited with %d and said %q, want %d and %q", tt.args, code, errs, tt.code, tt.want)
		}
	}
}

func TestSignSignsATokenThatTheAPIAccepts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if code, _, errs := command("keys", "-dir", dir, "web", "reservation"); code != 0 {
		t.Fatalf("keys exited with %d: %s", code, errs)
	}
	tests := []struct {
		name string
		args []string
		want apitoken.Caller
	}{
		{"a person", []string{"-key", filepath.Join(dir, "web.pem"), "-issuer", "web", "-audience", "facility", "-person", "someone", "-email", "someone@example.com"},
			apitoken.Caller{Kind: apitoken.Person, ID: "someone", Email: "someone@example.com", Roles: []string{}}},
		{"a person with roles", []string{"-key", filepath.Join(dir, "web.pem"), "-issuer", "web", "-audience", "facility", "-person", "staff-1", "-email", "staff-1@example.com", "-roles", " staff, ,auditor", "-lifetime", "1h"},
			apitoken.Caller{Kind: apitoken.Person, ID: "staff-1", Email: "staff-1@example.com", Roles: []string{"staff", "auditor"}}},
		{"the process of a context", []string{"-key", filepath.Join(dir, "reservation.pem"), "-issuer", "reservation", "-audience", "facility"},
			apitoken.Caller{Kind: apitoken.Process, ID: "reservation", Roles: []string{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, out, errs := command(append([]string{"sign"}, tt.args...)...)
			if code != 0 {
				t.Fatalf("sign exited with %d: %s", code, errs)
			}
			if !strings.HasSuffix(out, "\n") || strings.Count(out, "\n") != 1 {
				t.Errorf("sign printed %q, want one line", out)
			}
			caller, err := verifier(t, dir, "facility").Verify(strings.TrimSpace(out))
			if err != nil {
				t.Fatalf("the API refused the token: %v", err)
			}
			if caller.Kind != tt.want.Kind || caller.ID != tt.want.ID || caller.Email != tt.want.Email || !slices.Equal(caller.Roles, tt.want.Roles) {
				t.Errorf("the token names %+v, want %+v", caller, tt.want)
			}
			if _, err := verifier(t, dir, "reservation").Verify(strings.TrimSpace(out)); err == nil {
				t.Error("the API of another context accepted the token")
			}
		})
	}
}

func TestSignRefusesWhatItCannotSign(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if code, _, errs := command("keys", "-dir", dir, "web"); code != 0 {
		t.Fatalf("keys exited with %d: %s", code, errs)
	}
	key := filepath.Join(dir, "web.pem")
	tests := []struct {
		name string
		args []string
		code int
		want string
	}{
		{"no key", []string{"-issuer", "web", "-audience", "facility"}, 2, "sign needs -key, -issuer, and -audience"},
		{"no issuer", []string{"-key", key, "-audience", "facility"}, 2, "sign needs -key, -issuer, and -audience"},
		{"no audience", []string{"-key", key, "-issuer", "web", "-audience", "", "-person", "x"}, 2, "sign needs -key, -issuer, and -audience"},
		{"an argument more", []string{"-key", key, "-issuer", "web", "-audience", "facility", "more"}, 2, "takes no other argument"},
		{"roles without a person", []string{"-key", key, "-issuer", "web", "-audience", "facility", "-roles", "staff"}, 2, "give -person too"},
		{"an address without a person", []string{"-key", key, "-issuer", "web", "-audience", "facility", "-email", "someone@example.com"}, 2, "give -person too"},
		{"a person without an address", []string{"-key", key, "-issuer", "web", "-audience", "facility", "-person", "someone"}, 2, "give -email too"},
		{"a key that is missing", []string{"-key", filepath.Join(dir, "none.pem"), "-issuer", "web", "-audience", "facility"}, 1, "none.pem"},
		{"a public key", []string{"-key", filepath.Join(dir, "web.pub.pem"), "-issuer", "web", "-audience", "facility"}, 1, `web.pub.pem: no PEM block "PRIVATE KEY"`},
		{"an issuer that is no name", []string{"-key", key, "-issuer", "Web", "-audience", "facility"}, 1, `the issuer "Web"`},
		{"an audience that is no name", []string{"-key", key, "-issuer", "web", "-audience", "Facility"}, 1, `"Facility"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, out, errs := command(append([]string{"sign"}, tt.args...)...)
			if code != tt.code || out != "" || !strings.Contains(errs, tt.want) {
				t.Errorf("sign exited with %d, printed %q, and said %q; want %d, nothing, and %q", code, out, errs, tt.code, tt.want)
			}
		})
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{nil, {"help"}, {"keys", "-h"}, {"sign", "-unknown"}} {
		code, out, errs := command(args...)
		if code != 2 || out != "" || !strings.Contains(strings.ToLower(errs), "usage") {
			t.Errorf("%v exited with %d, printed %q, and said %q; want 2, nothing, and the usage", args, code, out, errs)
		}
	}
}
