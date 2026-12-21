package main

import (
	"bytes"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A small copy of the template: the files where the names appear, and the
// files that init must leave alone.
var templateFiles = map[string]string{
	"tools/go.mod":     "module github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools\n\ngo 1.27.4\n",
	"backend/main.go":  "package main\n\nimport _ \"github.com/ma-chisuke/go-nextjs-ddd-monorepo/backend/internal/platform\"\n",
	"package.json":     "{\n  \"name\": \"go-nextjs-ddd-monorepo\"\n}\n",
	"pyproject.toml":   "[project]\nname = \"go-nextjs-ddd-monorepo-tools\"\n",
	".golangci.yml":    "local-prefixes:\n  - github.com/ma-chisuke/go-nextjs-ddd-monorepo\n",
	".gitattributes":   "vendor/** linguist-vendored\n",
	"vendor/style.yml": "source: go-nextjs-ddd-monorepo\n",
	"docs/adr/template/TPL-0001-record-decisions-as-adrs.md": "# TPL-0001: in go-nextjs-ddd-monorepo\n",
	"tools/init/main.go":                   "const templateModule = \"github.com/ma-chisuke/go-nextjs-ddd-monorepo\"\n",
	"CHANGELOG.md":                         "# Changelog\n\n## 1.2.3\n\n- go-nextjs-ddd-monorepo grew.\n",
	".github/release-please-manifest.json": "{\n  \".\": \"1.2.3\"\n}\n",
	"image.bin":                            "go-nextjs-ddd-monorepo\x00binary",
}

func newTemplate(t *testing.T) string {
	t.Helper()
	return newRepository(t, templateFiles)
}

// newRepository commits the files to a new Git repository.
func newRepository(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "--all"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "--message", "template"},
	} {
		if _, err := git(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func initialized(t *testing.T, args ...string) (string, int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), args, &stdout, &stderr)
	return stdout.String(), code, stderr.String()
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(dir), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"add", "--all"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "--message", "init"},
	} {
		if _, err := git(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInitRenamesTheProject(t *testing.T) {
	dir := newTemplate(t)
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}

	want := map[string]string{
		"tools/go.mod":     "module github.com/acme/shop/tools\n\ngo 1.27.4\n",
		"backend/main.go":  "package main\n\nimport _ \"github.com/acme/shop/backend/internal/platform\"\n",
		"package.json":     "{\n  \"name\": \"shop\"\n}\n",
		"pyproject.toml":   "[project]\nname = \"shop-tools\"\n",
		".golangci.yml":    "local-prefixes:\n  - github.com/acme/shop\n",
		"CHANGELOG.md":     "# Changelog\n",
		"vendor/style.yml": templateFiles["vendor/style.yml"],
		"docs/adr/template/TPL-0001-record-decisions-as-adrs.md": templateFiles["docs/adr/template/TPL-0001-record-decisions-as-adrs.md"],
		"tools/init/main.go":                   templateFiles["tools/init/main.go"],
		".github/release-please-manifest.json": "{\n  \".\": \"0.0.0\"\n}\n",
		"image.bin":                            templateFiles["image.bin"],
	}
	for name, content := range want {
		if got := read(t, dir, name); got != content {
			t.Errorf("%s:\n got %q\nwant %q", name, got, content)
		}
	}
	for _, line := range []string{"tools/go.mod", "CHANGELOG.md", "reset to 0.0.0", "Next:"} {
		if !strings.Contains(out, line) {
			t.Errorf("the report lacks %q:\n%s", line, out)
		}
	}
	if strings.Contains(out, "vendor/style.yml") || strings.Contains(out, "TPL-0001") || strings.Contains(out, "tools/init/") {
		t.Errorf("the report lists a file that init must keep:\n%s", out)
	}
}

func TestInitTwiceChangesNothing(t *testing.T) {
	for _, module := range []string{"github.com/acme/shop", "github.com/acme/go-nextjs-ddd-monorepo-fork"} {
		t.Run(module, func(t *testing.T) {
			dir := newTemplate(t)
			if _, code, stderr := initialized(t, "-C", dir, "-module", module); code != 0 {
				t.Fatalf("first run: exit %d: %s", code, stderr)
			}
			first := read(t, dir, "tools/go.mod")
			commitAll(t, dir)
			out, code, stderr := initialized(t, "-C", dir, "-module", module)
			if code != 0 {
				t.Fatalf("second run: exit %d: %s", code, stderr)
			}
			if !strings.HasPrefix(out, "Nothing to change") {
				t.Errorf("second run changed files:\n%s", out)
			}
			if got := read(t, dir, "tools/go.mod"); got != first || got != "module "+module+"/tools\n\ngo 1.27.4\n" {
				t.Errorf("tools/go.mod after two runs: %q", got)
			}
		})
	}
}

func TestInitKeepsAModulePathThatHoldsTheTemplateName(t *testing.T) {
	dir := newTemplate(t)
	if _, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/go-nextjs-ddd-monorepo", "-name", "shop"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got := read(t, dir, ".golangci.yml"); got != "local-prefixes:\n  - github.com/acme/go-nextjs-ddd-monorepo\n" {
		t.Errorf(".golangci.yml: %q", got)
	}
	if got := read(t, dir, "package.json"); got != "{\n  \"name\": \"shop\"\n}\n" {
		t.Errorf("package.json: %q", got)
	}
}

func TestInitDryRunWritesNothing(t *testing.T) {
	dir := newTemplate(t)
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop", "-dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.HasPrefix(out, "Dry run") || !strings.Contains(out, "tools/go.mod") {
		t.Errorf("dry run report:\n%s", out)
	}
	if status, err := git(t.Context(), dir, "status", "--porcelain"); err != nil || status != "" {
		t.Errorf("dry run changed the working tree: %q %v", status, err)
	}
}

func TestInitRefusesUncommittedChanges(t *testing.T) {
	dir := newTemplate(t)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("draft\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code == 0 || !strings.Contains(stderr, "uncommitted changes") {
		t.Errorf("exit %d, stderr %q; want a refusal", code, stderr)
	}
	if got := read(t, dir, "package.json"); got != templateFiles["package.json"] {
		t.Errorf("init changed package.json after refusing: %q", got)
	}
}

func TestInitRejectsBadArguments(t *testing.T) {
	dir := newTemplate(t)
	for _, args := range [][]string{
		{"-module", ""},
		{"-module", "shop"},
		{"-module", "github.com/acme/shop/"},
		{"-module", "github.com/acme/shop", "-name", "Shop App"},
	} {
		if _, code, _ := initialized(t, append([]string{"-C", dir}, args...)...); code == 0 {
			t.Errorf("%v: exit 0, want an error", args)
		}
	}
}

// The English README of the sample template, and its translation with the
// marker of that text.
const (
	sampleReadme = "# go-nextjs-ddd-monorepo\n\n- [Guide](docs/guide.md)\n" +
		"<!-- init:remove:begin -->\n- [Facility](docs/contexts/facility/README.md)\n<!-- init:remove:end -->\n"
	sampleReadmeJa = "# go-nextjs-ddd-monorepo\n\n- [ガイド](docs/guide.ja.md)\n" +
		"<!-- init:remove:begin -->\n- [Facility](docs/contexts/facility/README.ja.md)\n<!-- init:remove:end -->\n"
)

// A small copy of the template with samples: paths that belong to them,
// files that are partly sample, and starter files.
func sampleFiles() map[string]string {
	files := map[string]string{
		"README.md":                    sampleReadme,
		"README.ja.md":                 sampleReadmeJa + "\n" + marker(sampleReadme) + "\n",
		"backend/cmd/facility/main.go": "package main\n",
		"backend/internal/platform/problem/problem.go": "package problem\n",
		"docs/contexts/facility/README.md":             "# Facility\n",
		"docs/problems/not-found.md":                   "# Nothing is at this URL\n",
		"docs/problems/room-not-found.md":              "# The room does not exist\n",
		"docs/problems/room-not-found.ja.md":           "# 部屋がない\n",
		"infra/live/system.hcl": "locals {\n  system = \"room-booking\"\n  contexts = [\n    # init:remove:begin\n    \"facility\",\n" +
			"    # init:remove:end\n  ]\n}\n",
		// What proves the template on the samples, and the machinery of the
		// evaluation, which stays.
		"tools/selftest/selftest.sh":                           "#!/usr/bin/env bash\n",
		"make/selftest.mk":                                     "CHECK_ALL_TARGETS += selftest\n",
		"evals/tasks/rename-room/task.txt":                     "Rename a room.\n",
		"evals/results/README.md":                              "# The runs so far\n",
		"evals/run.sh":                                         "#!/usr/bin/env bash\n",
		"frontend/src/app/page.tsx":                            "export default function RoomsPage() {}\n",
		"frontend/src/app/globals.css":                         "/* init:remove:begin */\n.room {}\n/* init:remove:end */\nbody {}\n",
		"tools/init/starter/frontend/src/app/page.tsx.starter": "// go-nextjs-ddd-monorepo\nexport default function HomePage() {}\n",
		"tools/init/starter/frontend/src/lib/new.ts.starter":   "export const name = \"go-nextjs-ddd-monorepo\";\n",
		// init leaves the records of the template alone, markers and all.
		"docs/adr/template/TPL-0026-init.md": "# init:remove:begin, alone\n",
	}
	for name, content := range templateFiles {
		files[name] = content
	}
	return files
}

func marker(english string) string {
	return restamp("<!-- i18n-source: x -->", "README.md", english)
}

func exists(t *testing.T, dir, name string) bool {
	t.Helper()
	_, err := os.Lstat(filepath.Join(dir, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func TestInitRemovesTheSamples(t *testing.T) {
	dir := newRepository(t, sampleFiles())
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}

	for _, name := range []string{
		"backend/cmd/facility", "docs/contexts/facility", "docs/problems/room-not-found.md",
		"docs/problems/room-not-found.ja.md", "tools/init/starter",
		"tools/selftest", "make/selftest.mk", "evals/tasks", "evals/results",
		// Directories that the removal leaves empty go too, as Git keeps none.
		"backend/cmd", "docs/contexts", "make",
	} {
		if exists(t, dir, name) {
			t.Errorf("%s is still there", name)
		}
	}
	readme := "# shop\n\n- [Guide](docs/guide.md)\n"
	want := map[string]string{
		"README.md":    readme,
		"README.ja.md": "# shop\n\n- [ガイド](docs/guide.ja.md)\n\n" + marker(readme) + "\n",
		"backend/internal/platform/problem/problem.go": "package problem\n",
		"docs/problems/not-found.md":                   "# Nothing is at this URL\n",
		"infra/live/system.hcl":                        "locals {\n  system = \"shop\"\n  contexts = [\n  ]\n}\n",
		"evals/run.sh":                                 "#!/usr/bin/env bash\n",
		"frontend/src/app/globals.css":                 "body {}\n",
		"frontend/src/app/page.tsx":                    "// shop\nexport default function HomePage() {}\n",
		"frontend/src/lib/new.ts":                      "export const name = \"shop\";\n",
		"docs/adr/template/TPL-0026-init.md":           "# init:remove:begin, alone\n",
		"tools/init/main.go":                           templateFiles["tools/init/main.go"],
	}
	for name, content := range want {
		if got := read(t, dir, name); got != content {
			t.Errorf("%s:\n got %q\nwant %q", name, got, content)
		}
	}
	for _, line := range []string{
		"backend/cmd/facility",
		"removed (sample)",
		"tools/selftest",
		"removed (proves the template on the samples)",
		"README.md",
		"removed 3 lines in 1 sample region; renamed 1 line",
		"i18n-source marker updated",
		"written from tools/init/starter/frontend/src/app/page.tsx.starter; renamed 1 line",
		"tools/init/starter",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("the report lacks %q:\n%s", line, out)
		}
	}
	if strings.Contains(out, "docs/problems/not-found.md") || strings.Contains(out, "TPL-0026") {
		t.Errorf("the report lists a file that init must keep:\n%s", out)
	}
}

func TestInitKeepsTheSamples(t *testing.T) {
	files := sampleFiles()
	dir := newRepository(t, files)
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop", "-keep-samples")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, name := range []string{
		"backend/cmd/facility/main.go", "docs/problems/room-not-found.md", "infra/live/system.hcl",
		"frontend/src/app/page.tsx", "frontend/src/app/globals.css",
		"tools/init/starter/frontend/src/app/page.tsx.starter",
		"tools/selftest/selftest.sh", "evals/tasks/rename-room/task.txt",
	} {
		if got := read(t, dir, name); got != files[name] {
			t.Errorf("%s:\n got %q\nwant %q", name, got, files[name])
		}
	}
	if exists(t, dir, "frontend/src/lib/new.ts") {
		t.Error("init -keep-samples wrote a starter file")
	}
	// The names are replaced, and the translation follows its English file.
	readme := strings.ReplaceAll(sampleReadme, "go-nextjs-ddd-monorepo", "shop")
	if got, want := read(t, dir, "README.ja.md"), strings.ReplaceAll(sampleReadmeJa, "go-nextjs-ddd-monorepo", "shop")+"\n"+marker(readme)+"\n"; got != want {
		t.Errorf("README.ja.md:\n got %q\nwant %q", got, want)
	}
	if strings.Contains(out, "sample") || strings.Contains(out, "starter") {
		t.Errorf("init -keep-samples reports a change to the samples:\n%s", out)
	}
}

func TestInitTwiceChangesNothingWithTheSamples(t *testing.T) {
	// A name that holds the short name of the sample system is not replaced
	// again by the second run.
	for _, args := range [][]string{{}, {"-keep-samples"}, {"-name", "room-booking-2"}} {
		t.Run(strings.Join(append([]string{"init"}, args...), " "), func(t *testing.T) {
			dir := newRepository(t, sampleFiles())
			args = append([]string{"-C", dir, "-module", "github.com/acme/shop"}, args...)
			if _, code, stderr := initialized(t, args...); code != 0 {
				t.Fatalf("first run: exit %d: %s", code, stderr)
			}
			commitAll(t, dir)
			out, code, stderr := initialized(t, args...)
			if code != 0 {
				t.Fatalf("second run: exit %d: %s", code, stderr)
			}
			if !strings.HasPrefix(out, "Nothing to change") {
				t.Errorf("second run changed files:\n%s", out)
			}
		})
	}
}

func TestInitDryRunListsTheSamplesAndWritesNothing(t *testing.T) {
	dir := newRepository(t, sampleFiles())
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop", "-dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, line := range []string{"Dry run", "backend/cmd/facility", "removed 3 lines in 1 sample region", "written from tools/init/starter/"} {
		if !strings.Contains(out, line) {
			t.Errorf("the dry run report lacks %q:\n%s", line, out)
		}
	}
	if status, err := git(t.Context(), dir, "status", "--porcelain", "--ignored"); err != nil || status != "" {
		t.Errorf("dry run changed the working tree: %q %v", status, err)
	}
}

func TestInitRefusesRegionsThatDoNotPairUp(t *testing.T) {
	tests := []struct {
		name, text, finding string
	}{
		{"a begin without an end", "a\n# init:remove:begin\nb\n", "bad.txt:2: [init/region] init:remove:begin without an init:remove:end after it"},
		{"an end without a begin", "a\n// init:remove:end\n", "bad.txt:2: [init/region] init:remove:end without an init:remove:begin before it"},
		{"a begin inside a region", "# init:remove:begin\n# init:remove:begin\n# init:remove:end\n", "bad.txt:2: [init/region] init:remove:begin inside the region that begins at line 1"},
		{"a marker after code", "x := 1 // init:remove:begin\n// init:remove:end\n", "bad.txt:1: [init/region] a marker line holds one marker in a comment, and nothing else"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := sampleFiles()
			files["bad.txt"] = tt.text
			dir := newRepository(t, files)
			_, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
			if code == 0 || !strings.Contains(stderr, tt.finding) {
				t.Errorf("exit %d, stderr %q; want a refusal with %q", code, stderr, tt.finding)
			}
			if status, err := git(t.Context(), dir, "status", "--porcelain"); err != nil || status != "" {
				t.Errorf("init changed the working tree after refusing: %q %v", status, err)
			}
		})
	}
}

func TestInitRefusesAStarterWithoutItsSuffix(t *testing.T) {
	files := sampleFiles()
	files["tools/init/starter/frontend/page.tsx"] = "export default function Page() {}\n"
	dir := newRepository(t, files)
	_, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code == 0 || !strings.Contains(stderr, "tools/init/starter/frontend/page.tsx: the name of a starter file") {
		t.Errorf("exit %d, stderr %q; want a refusal", code, stderr)
	}
	if status, err := git(t.Context(), dir, "status", "--porcelain"); err != nil || status != "" {
		t.Errorf("init changed the working tree after refusing: %q %v", status, err)
	}
}

// A starter file in both languages with the placeholders of the template, and
// a file that is no starter, whose placeholders stay.
func placeholderFiles() map[string]string {
	files := sampleFiles()
	files["tools/init/starter/docs/start.md.starter"] = "# go-nextjs-ddd-monorepo\n\nFrom <init:template:url>, at init:template:commit:\n\n" +
		"    git show init:template:commit:README.md\n"
	files["tools/init/starter/docs/start.ja.md.starter"] = "# go-nextjs-ddd-monorepo\n\n<init:template:url> の init:template:commit から。\n\n" +
		"<!-- i18n-source: start.md sha256:0 -->\n"
	files["docs/other.md"] = "No starter: <init:template:url>, init:template:commit.\n"
	return files
}

func TestInitFillsInThePlaceholdersOfTheStarters(t *testing.T) {
	files := placeholderFiles()
	dir := newRepository(t, files)
	head, err := git(t.Context(), dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	head = strings.TrimSpace(head)
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}

	// The names are replaced first; the URL of the template keeps them.
	start := "# shop\n\nFrom <https://github.com/ma-chisuke/go-nextjs-ddd-monorepo>, at " + head + ":\n\n" +
		"    git show " + head + ":README.md\n"
	want := map[string]string{
		"docs/start.md": start,
		// The marker of the translation is that of the English text with the
		// placeholders filled in.
		"docs/start.ja.md": "# shop\n\n<https://github.com/ma-chisuke/go-nextjs-ddd-monorepo> の " + head + " から。\n\n" +
			restamp("<!-- i18n-source: x -->", "start.md", start) + "\n",
		"docs/other.md": files["docs/other.md"],
	}
	for name, content := range want {
		if got := read(t, dir, name); got != content {
			t.Errorf("%s:\n got %q\nwant %q", name, got, content)
		}
	}
	if !strings.Contains(out, "written from tools/init/starter/docs/start.md.starter; renamed 1 line; the URL and the commit of the template filled in") {
		t.Errorf("the report lacks the placeholders of docs/start.md:\n%s", out)
	}
	if strings.Contains(out, "docs/other.md") {
		t.Errorf("the report lists a file that is no starter:\n%s", out)
	}

	commitAll(t, dir)
	out, code, stderr = initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code != 0 || !strings.HasPrefix(out, "Nothing to change") {
		t.Errorf("second run: exit %d, %s%s", code, out, stderr)
	}
	if got := read(t, dir, "docs/start.md"); got != start {
		t.Errorf("docs/start.md after the second run:\n got %q\nwant %q", got, start)
	}
}

func TestInitDryRunListsThePlaceholdersAndWritesNothing(t *testing.T) {
	dir := newRepository(t, placeholderFiles())
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop", "-dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "docs/start.ja.md") || !strings.Contains(out, "the URL and the commit of the template filled in") {
		t.Errorf("the dry run report lacks the placeholders:\n%s", out)
	}
	if status, err := git(t.Context(), dir, "status", "--porcelain", "--ignored"); err != nil || status != "" {
		t.Errorf("dry run changed the working tree: %q %v", status, err)
	}
}

func TestInitRefusesAURLOfTheTemplateOutsideAnAutolink(t *testing.T) {
	files := sampleFiles()
	files["tools/init/starter/docs/start.md.starter"] = "From init:template:url.\n"
	dir := newRepository(t, files)
	_, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop")
	if code == 0 || !strings.Contains(stderr, "tools/init/starter/docs/start.md.starter: a starter writes the URL of the template as an autolink") {
		t.Errorf("exit %d, stderr %q; want a refusal", code, stderr)
	}
	if status, err := git(t.Context(), dir, "status", "--porcelain"); err != nil || status != "" {
		t.Errorf("init changed the working tree after refusing: %q %v", status, err)
	}
}

func TestCutRegions(t *testing.T) {
	tests := []struct {
		name, text, want string
		regions, lines   int
		findings         []string
	}{
		{name: "no marker", text: "a\nb\n", want: "a\nb\n"},
		{
			name:    "the comments of each language",
			text:    "a\n# init:remove:begin\nb\n# init:remove:end\nc\n  // init:remove:begin the samples\nd\n  // init:remove:end\ne\n<!-- init:remove:begin -->\nf\n<!-- init:remove:end -->\ng\n{/* init:remove:begin */}\nh\n{/* init:remove:end */}\n/* init:remove:begin */\n-- init:remove:end\n",
			want:    "a\nc\ne\ng\n",
			regions: 5, lines: 14,
		},
		{name: "a region at the end, without a line break", text: "a\n# init:remove:begin\nb\n# init:remove:end", want: "a\n", regions: 1, lines: 3},
		{name: "a line break of Windows", text: "a\r\n# init:remove:begin\r\nb\r\n# init:remove:end\r\nc\r\n", want: "a\r\nc\r\n", regions: 1, lines: 3},
		{
			name:     "two markers on one line",
			text:     "# init:remove:begin init:remove:end\n",
			want:     "",
			findings: []string{"f:1: [init/region] a marker line holds one marker in a comment, and nothing else"},
		},
		{
			name:     "a marker that is not a comment",
			text:     "init:remove:begin\n# init:remove:end\n",
			findings: []string{"f:1: [init/region] a marker line holds one marker in a comment, and nothing else", "f:2: [init/region] init:remove:end without an init:remove:begin before it"},
		},
		{
			name:     "a comment that is not closed",
			text:     "<!-- init:remove:begin\n-->\n",
			findings: []string{"f:1: [init/region] a marker line holds one marker in a comment, and nothing else"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, regions, lines, findings := cutRegions("f", tt.text)
			if len(tt.findings) > 0 || len(findings) > 0 {
				if strings.Join(findings, "\n") != strings.Join(tt.findings, "\n") {
					t.Errorf("findings:\n got %q\nwant %q", findings, tt.findings)
				}
				return
			}
			if got != tt.want || regions != tt.regions || lines != tt.lines {
				t.Errorf("cutRegions() = %q, %d regions, %d lines; want %q, %d, %d", got, regions, lines, tt.want, tt.regions, tt.lines)
			}
		})
	}
}

func TestRestamp(t *testing.T) {
	stamped := "# 見出し\n\n<!-- i18n-source: README.md sha256:" +
		"fdc8c7d8e9a2f8a5c1a7e4e1b6c1d2d5c1c4b3e6a5f3a4b2c1d0e9f8a7b6c5d4 -->\n"
	got := restamp(stamped, "README.md", "# Title\n")
	if !strings.HasPrefix(got, "# 見出し\n\n<!-- i18n-source: README.md sha256:") || got == stamped {
		t.Errorf("restamp() = %q; want a new marker", got)
	}
	if again := restamp(got, "README.md", "# Title\n"); again != got {
		t.Errorf("restamp() twice = %q, want %q", again, got)
	}
	if plain := "# 見出し\n"; restamp(plain, "README.md", "# Title\n") != plain {
		t.Error("restamp() changed a translation without a marker")
	}
}

// The paths that serve the repository of the template alone.
func repositoryFiles() map[string]string {
	files := map[string]string{
		".github/ISSUE_TEMPLATE/template-feedback.yml": "name: Feedback on the template\n",
		".github/workflows/ci.yml":                     "name: CI\n",
		".claude/skills/triage-feedback/SKILL.md":      "# Check feedback on the template\n",
		".claude/skills/template-feedback/SKILL.md":    "# Send feedback on the template\n",
	}
	for name, content := range sampleFiles() {
		files[name] = content
	}
	return files
}

func TestInitRemovesWhatServesTheRepositoryOfTheTemplate(t *testing.T) {
	for _, args := range [][]string{nil, {"-keep-samples"}} {
		t.Run(strings.Join(append([]string{"init"}, args...), " "), func(t *testing.T) {
			dir := newRepository(t, repositoryFiles())
			out, code, stderr := initialized(t, append([]string{"-C", dir, "-module", "github.com/acme/shop"}, args...)...)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			for _, name := range []string{
				".github/ISSUE_TEMPLATE/template-feedback.yml", ".claude/skills/triage-feedback",
				// The directory that the removal leaves empty goes too.
				".github/ISSUE_TEMPLATE",
			} {
				if exists(t, dir, name) {
					t.Errorf("%s is still there", name)
				}
			}
			// What a project uses to send its feedback stays.
			for _, name := range []string{".claude/skills/template-feedback/SKILL.md", ".github/workflows/ci.yml"} {
				if !exists(t, dir, name) {
					t.Errorf("%s is gone", name)
				}
			}
			if !strings.Contains(out, "removed (serves the repository of the template)") {
				t.Errorf("the report lacks the removal:\n%s", out)
			}
		})
	}
}

func TestInitRecordsTheVersionOfTheTemplate(t *testing.T) {
	for _, args := range [][]string{nil, {"-keep-samples"}} {
		t.Run(strings.Join(append([]string{"init"}, args...), " "), func(t *testing.T) {
			dir := newRepository(t, repositoryFiles())
			hash := func(rev string) string {
				out, err := git(t.Context(), dir, "rev-parse", rev)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(out)
			}
			commit, tree := hash("HEAD"), hash("HEAD^{tree}")
			date, err := git(t.Context(), dir, "show", "--no-patch", "--format=%cs", "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			// A module path that holds the URL of the template must not change the record.
			module := "github.com/ma-chisuke/go-nextjs-ddd-monorepo-fork"
			run := append([]string{"-C", dir, "-module", module}, args...)
			out, code, stderr := initialized(t, run...)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			want := "# Written by `make init`: the version of the template that this repository\n" +
				"# was made from, and the arguments of init. `make template-update` writes it\n" +
				"# again when the repository takes a later version\n" +
				"# (docs/guides/template-update.md). Feedback on the template names the\n" +
				"# version, and leaves out the tables, which name the project\n" +
				"# (docs/guides/template-feedback.md).\n" +
				"url = \"https://github.com/ma-chisuke/go-nextjs-ddd-monorepo\"\n" +
				"version = \"1.2.3\"\n" +
				"commit = \"" + commit + "\"\n" +
				"tree = \"" + tree + "\"\n" +
				"date = \"" + strings.TrimSpace(date) + "\"\n" +
				"\n" +
				"# The arguments of init, which the update passes to the init of each version.\n" +
				"[init]\n" +
				"module = \"" + module + "\"\n" +
				"name = \"go-nextjs-ddd-monorepo-fork\"\n" +
				"keep-samples = " + strconv.FormatBool(args != nil) + "\n"
			if args == nil {
				// The run that removes the samples writes the starter files,
				// which name the commit that it runs on.
				want += "\n# The commit that the starter files name, which holds the samples.\n" +
					"[starter]\n" +
					"commit = \"" + commit + "\"\n"
			}
			if got := read(t, dir, originPath); got != want {
				t.Errorf("%s:\n got %q\nwant %q", originPath, got, want)
			}
			if len(strings.TrimSpace(date)) != len("2006-01-02") {
				t.Errorf("the day of the commit is %q", date)
			}
			if !strings.Contains(out, "written: the version of the template") {
				t.Errorf("the report lacks the record:\n%s", out)
			}

			// A second run is on a later commit, and leaves the record alone.
			commitAll(t, dir)
			out, code, stderr = initialized(t, run...)
			if code != 0 {
				t.Fatalf("second run: exit %d: %s", code, stderr)
			}
			if !strings.HasPrefix(out, "Nothing to change") {
				t.Errorf("second run changed files:\n%s", out)
			}
			if got := read(t, dir, originPath); got != want {
				t.Errorf("%s after two runs:\n got %q\nwant %q", originPath, got, want)
			}
		})
	}
}

// The record names a release only where the manifest of the template holds
// one: not before the first release, not without a manifest, not for a
// version that is none, and not in a project that was initialized before init
// wrote the record, whose manifest names its own releases.
func TestInitRecordsNoReleaseWhereTheTemplateHasNone(t *testing.T) {
	released := "{\n  \".\": \"1.2.3\"\n}\n"
	cases := []struct {
		name     string
		files    func() map[string]string
		manifest string
	}{
		{"before the first release", repositoryFiles, "{}\n"},
		{"without a manifest", repositoryFiles, ""},
		{"the version of a project", repositoryFiles, "{\n  \".\": \"0.0.0\"\n}\n"},
		{"no version", repositoryFiles, "{\n  \".\": \"1.2\\\"\\nurl = \\\"x\"\n}\n"},
		{"a project that has releases", sampleFiles, released},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := c.files()
			if c.manifest == "" {
				delete(files, manifestPath)
			} else {
				files[manifestPath] = c.manifest
			}
			dir := newRepository(t, files)
			if _, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop"); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			got := read(t, dir, originPath)
			if strings.Contains(got, "\nversion = ") || strings.Count(got, "url = ") != 1 {
				t.Errorf("%s names a release that the template does not have:\n%s", originPath, got)
			}
			if !strings.Contains(got, "commit = ") {
				t.Errorf("%s lacks the commit:\n%s", originPath, got)
			}
		})
	}
}

// A repository that was initialized before init wrote the record gets none
// from a later run: the commit of that run is not the version of the template.
func TestInitRecordsNoVersionWhenNothingElseChanges(t *testing.T) {
	dir := newTemplate(t)
	run := []string{"-C", dir, "-module", "github.com/acme/shop"}
	if _, code, stderr := initialized(t, run...); code != 0 {
		t.Fatalf("first run: exit %d: %s", code, stderr)
	}
	if err := os.Remove(filepath.Join(dir, originPath)); err != nil {
		t.Fatal(err)
	}
	commitAll(t, dir)
	out, code, stderr := initialized(t, run...)
	if code != 0 {
		t.Fatalf("second run: exit %d: %s", code, stderr)
	}
	if !strings.HasPrefix(out, "Nothing to change") {
		t.Errorf("second run changed files:\n%s", out)
	}
	if exists(t, dir, originPath) {
		t.Errorf("a run that changed nothing else wrote %s", originPath)
	}
}

func TestInitDryRunDoesNotRecordTheVersion(t *testing.T) {
	dir := newTemplate(t)
	out, code, stderr := initialized(t, "-C", dir, "-module", "github.com/acme/shop", "-dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if exists(t, dir, originPath) {
		t.Errorf("a dry run wrote %s", originPath)
	}
	if !strings.Contains(out, originPath) {
		t.Errorf("the dry run does not list %s:\n%s", originPath, out)
	}
}

// write puts files of the project into the repository and commits them.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commitAll(t, dir)
}

// Files that a project writes after init, at paths that the samples or the
// repository of the template had.
var projectFiles = map[string]string{
	"infra/live/_units/contexts/ordering.hcl":         "# The unit of Ordering.\n",
	"infra/live/stg/contexts/ordering/terragrunt.hcl": "# Ordering in stg.\n",
	"docs/problems/cancellation-too-late.md":          "# The order can no longer be canceled\n",
	"docs/problems/cancellation-too-late.ja.md":       "# 注文はもう取り消せない\n",
	"backend/internal/reservation/doc.go":             "package reservation\n",
	".claude/skills/triage-feedback/SKILL.md":         "# A skill of the project\n",
	".github/ISSUE_TEMPLATE/template-feedback.yml":    "name: A form of the project\n",
}

func TestInitRemovesNothingAgain(t *testing.T) {
	for _, args := range [][]string{nil, {"-keep-samples"}} {
		t.Run(strings.Join(append([]string{"init"}, args...), " "), func(t *testing.T) {
			dir := newRepository(t, repositoryFiles())
			run := append([]string{"-C", dir, "-module", "github.com/acme/shop"}, args...)
			if _, code, stderr := initialized(t, run...); code != 0 {
				t.Fatalf("first run: exit %d: %s", code, stderr)
			}
			commitAll(t, dir)
			files := projectFiles
			if args != nil {
				// With the samples, the paths of the samples are still theirs.
				files = map[string]string{
					".claude/skills/triage-feedback/SKILL.md":      projectFiles[".claude/skills/triage-feedback/SKILL.md"],
					".github/ISSUE_TEMPLATE/template-feedback.yml": projectFiles[".github/ISSUE_TEMPLATE/template-feedback.yml"],
				}
			}
			write(t, dir, files)
			out, code, stderr := initialized(t, run...)
			if code != 0 {
				t.Fatalf("second run: exit %d: %s", code, stderr)
			}
			if !strings.HasPrefix(out, "Nothing to change") {
				t.Errorf("second run changed files:\n%s", out)
			}
			for name, content := range files {
				if !exists(t, dir, name) {
					t.Errorf("%s of the project is gone", name)
				} else if got := read(t, dir, name); got != content {
					t.Errorf("%s: got %q, want %q", name, got, content)
				}
			}
		})
	}
}

// A project that kept the samples removes them later, and keeps the units of
// its own contexts, which are in the directories of the units of the samples.
func TestInitRemovesTheSamplesLaterAndKeepsTheUnitsOfTheProject(t *testing.T) {
	files := sampleFiles()
	files["infra/live/_units/contexts/reservation.hcl"] = "# The unit of Reservation.\n"
	files["infra/live/stg/contexts/reservation/terragrunt.hcl"] = "# Reservation in stg.\n"
	dir := newRepository(t, files)
	run := []string{"-C", dir, "-module", "github.com/acme/shop"}
	if _, code, stderr := initialized(t, append(run, "-keep-samples")...); code != 0 {
		t.Fatalf("first run: exit %d: %s", code, stderr)
	}
	commitAll(t, dir)
	units := map[string]string{
		"infra/live/_units/contexts/ordering.hcl":         projectFiles["infra/live/_units/contexts/ordering.hcl"],
		"infra/live/stg/contexts/ordering/terragrunt.hcl": projectFiles["infra/live/stg/contexts/ordering/terragrunt.hcl"],
	}
	write(t, dir, units)
	if _, code, stderr := initialized(t, run...); code != 0 {
		t.Fatalf("second run: exit %d: %s", code, stderr)
	}
	for _, name := range []string{"infra/live/_units/contexts/reservation.hcl", "infra/live/stg/contexts/reservation", "backend/internal/reservation"} {
		if exists(t, dir, name) {
			t.Errorf("%s of the samples is still there", name)
		}
	}
	for name := range units {
		if !exists(t, dir, name) {
			t.Errorf("%s of the project is gone", name)
		}
	}
}

// flagsOf reads the table [init] of a record as `make template-update` does
// (tools/scripts/template-update.sh): each line <name> = <value> up to the
// next table is a flag of init, -<name>=<value>, without the quotes of a
// string.
func flagsOf(t *testing.T, record string) []string {
	t.Helper()
	_, table, found := strings.Cut(record, "\n"+originTable+"\n")
	if !found {
		t.Fatalf("%s has no table %s:\n%s", originPath, originTable, record)
	}
	var flags []string
	for line := range strings.Lines(table) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			break // the next table
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, " = ")
		if !ok {
			t.Fatalf("a line of the table %s is no argument: %q", originTable, line)
		}
		flags = append(flags, "-"+name+"="+strings.Trim(value, `"`))
	}
	return flags
}

func TestInitRecordsItsArguments(t *testing.T) {
	cases := []struct {
		args []string
		want []string
	}{
		{nil, []string{"-module=github.com/acme/shop", "-name=shop", "-keep-samples=false"}},
		{[]string{"-name", "store"}, []string{"-module=github.com/acme/shop", "-name=store", "-keep-samples=false"}},
		{[]string{"-keep-samples"}, []string{"-module=github.com/acme/shop", "-name=shop", "-keep-samples=true"}},
	}
	for _, c := range cases {
		t.Run(strings.Join(append([]string{"init"}, c.args...), " "), func(t *testing.T) {
			dir := newRepository(t, repositoryFiles())
			if _, code, stderr := initialized(t, append([]string{"-C", dir, "-module", "github.com/acme/shop"}, c.args...)...); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			record := read(t, dir, originPath)
			if got := flagsOf(t, record); strings.Join(got, " ") != strings.Join(c.want, " ") {
				t.Errorf("the arguments in %s:\n got %q\nwant %q\n%s", originPath, got, c.want, record)
			}
		})
	}
}

// clone makes a second repository with the commit of dir.
func clone(t *testing.T, dir string) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "clone")
	if _, err := git(t.Context(), dir, "clone", "--quiet", dir, other); err != nil {
		t.Fatal(err)
	}
	return other
}

// treeOf is the tree that a commit of what init left in dir would hold.
func treeOf(t *testing.T, dir string) string {
	t.Helper()
	if _, err := git(t.Context(), dir, "add", "--all"); err != nil {
		t.Fatal(err)
	}
	tree, err := git(t.Context(), dir, "write-tree")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(tree)
}

// The update runs init on two versions of the template and takes the diff
// between the results, which must hold only what changed between the
// versions: init gives the same tree for the same files, commit, and
// arguments, run after run, and the arguments that it records give that tree
// again.
func TestInitGivesTheSameTreeForTheSameInput(t *testing.T) {
	for _, args := range [][]string{
		{"-module", "github.com/acme/shop"},
		{"-module", "github.com/acme/shop", "-name", "store", "-keep-samples"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			files := repositoryFiles()
			for name, content := range placeholderFiles() {
				files[name] = content
			}
			dir := newRepository(t, files)
			clones := []string{clone(t, dir), clone(t, dir), clone(t, dir)}
			if _, code, stderr := initialized(t, append([]string{"-C", dir}, args...)...); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr)
			}
			want := treeOf(t, dir)
			recorded := flagsOf(t, read(t, dir, originPath))
			for i, other := range clones {
				run := args
				if i > 0 {
					run = recorded
				}
				if _, code, stderr := initialized(t, append([]string{"-C", other}, run...)...); code != 0 {
					t.Fatalf("init %v: exit %d: %s", run, code, stderr)
				}
				if got := treeOf(t, other); got != want {
					diff, _ := git(t.Context(), other, "diff", "--cached", "--stat", want)
					t.Errorf("init %v gives the tree %s, and the first run %s:\n%s", run, got, want, diff)
				}
			}
		})
	}
}

// A project that kept the samples and removes them later with a second run of
// init is a project without the samples: the update must initialize the
// template without them.
func TestInitRecordsThatTheSamplesAreRemovedLater(t *testing.T) {
	dir := newRepository(t, repositoryFiles())
	run := []string{"-C", dir, "-module", "github.com/acme/shop"}
	if _, code, stderr := initialized(t, append(run, "-keep-samples")...); code != 0 {
		t.Fatalf("first run: exit %d: %s", code, stderr)
	}
	commitAll(t, dir)
	kept := read(t, dir, originPath)
	if !strings.HasSuffix(kept, "\nkeep-samples = true\n") {
		t.Fatalf("%s after init -keep-samples:\n%s", originPath, kept)
	}
	out, code, stderr := initialized(t, run...)
	if code != 0 {
		t.Fatalf("second run: exit %d: %s", code, stderr)
	}
	// The version stays: the files of the template are those of the first
	// run. The starter files name the commit of the second.
	head, err := git(t.Context(), dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSuffix(kept, "true\n") + "false\n\n" + starter(strings.TrimSpace(head))
	if got := read(t, dir, originPath); got != want {
		t.Errorf("%s after the samples were removed:\n got %q\nwant %q", originPath, got, want)
	}
	if !strings.Contains(out, "keep-samples = false: the samples are removed") {
		t.Errorf("the report lacks the record:\n%s", out)
	}
	commitAll(t, dir)
	if out, code, stderr := initialized(t, run...); code != 0 || !strings.HasPrefix(out, "Nothing to change") {
		t.Errorf("third run: exit %d, %s%s", code, out, stderr)
	}
}

func TestSamplesRemoved(t *testing.T) {
	tests := []struct {
		name, record, want string
	}{
		{
			name:   "a record with the arguments",
			record: "url = \"u\"\n\n[init]\nmodule = \"m\"\nkeep-samples = true\n",
			want:   "url = \"u\"\n\n[init]\nmodule = \"m\"\nkeep-samples = false\n\n" + starter("c"),
		},
		{
			name:   "a record of an init that recorded no arguments",
			record: "url = \"u\"\ncommit = \"c0\"\n",
			want:   "url = \"u\"\ncommit = \"c0\"\n\n" + starter("c"),
		},
		{
			name:   "a line of that name outside the table",
			record: "keep-samples = true\n\n[other]\nkeep-samples = true\n",
			want:   "keep-samples = true\n\n[other]\nkeep-samples = true\n\n" + starter("c"),
		},
		{
			name:   "a record with the table already",
			record: "[init]\nkeep-samples = false\n\n[starter]\ncommit = \"c0\"\n",
			want:   "[init]\nkeep-samples = false\n\n[starter]\ncommit = \"c0\"\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := samplesRemoved(tt.record, "c"); got != tt.want {
				t.Errorf("samplesRemoved(%q) = %q, want %q", tt.record, got, tt.want)
			}
		})
	}
}

// `make template-update` builds the init of two versions of the template
// without the network (GOPROXY=off), so init imports the standard library
// alone: the first element of a path of the standard library has no dot.
func TestInitImportsTheStandardLibraryAlone(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") {
				t.Errorf("%s imports %s, which is not in the standard library", name, path)
			}
		}
	}
}
