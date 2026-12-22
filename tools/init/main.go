// Command init turns a repository created from the template into a project
// of its own. It removes the sample bounded contexts of the template, replaces
// the Go module path and the project name of the template in every tracked
// file, resets the changelog and the release manifest, and prints what
// changed and what to do next.
//
//	go run ./init -C <repository> -module github.com/<owner>/<repo> [-name <name>] [-keep-samples] [-dry-run]
//
// `make init` runs it. It refuses to run on a working tree with uncommitted
// changes, and a second run with the same arguments changes nothing.
//
// The samples go in three steps, which -keep-samples skips (TPL-0026):
//
//   - The paths of samplePaths belong to the samples alone, or prove the
//     template on them, and are removed.
//   - In a file that is partly sample, each region from a line that holds
//     init:remove:begin to the next line that holds init:remove:end, both
//     lines included, is removed. A marker line holds the marker in a comment
//     and nothing else, so that the cut leaves no half line.
//   - Each file under tools/init/starter/, named after a path of the
//     repository with the suffix .starter, is written over that path, where a
//     region is not enough. The directory is removed afterwards.
//
// The short name of the sample system then becomes the project name, as the
// names of the template do.
//
// After the names, init fills in two placeholders in each starter file, and
// in no other file, so that the project can still find the samples:
//
//   - init:template:url becomes the URL of the template, https:// and the
//     module path of the template. A starter writes it as an autolink of
//     Markdown, <init:template:url>, and init leaves the names of the
//     template in that link alone when it replaces them, so that a second run
//     changes nothing.
//   - init:template:commit becomes the full hash of the commit that init runs
//     on: the working tree is clean, so that commit still holds the samples.
//
// init removes the samples once: in a repository without the starter files,
// the samples are gone, and a path that a sample had belongs to the project.
//
// With the samples and without them, init removes what serves the repository
// of the template alone (repositoryPaths), and records the version of the
// template in .template-origin.toml, once: the commit that it runs on, the
// tree of that commit, and its day, which the feedback of the project on the
// template names (TPL-0027), and the last release of the template, where it
// has one (TPL-0028). The record holds the arguments of init too, which
// `make template-update` passes to the init of two versions of the template
// to take the diff between them (TPL-0029). A run that changes nothing else
// writes no record: the repository was initialized before, on another
// commit. A later run that removes the samples says so in the record.
// The record holds the commit that the starter files name too, so that the
// update can give the starter files of the template that commit.
//
// The update compares what init leaves of two versions, so init gives the
// same files for the same input: the tracked files, the commit, and the
// arguments. It reads no clock and no network, and the order of a map never
// reaches a file. It imports the standard library alone, so that the update
// builds the init of any version without a download.
//
// Every file is read and every region checked before anything is written:
// a marker without its partner changes nothing at all. A translation whose
// English file changed gets a new i18n-source marker (TPL-0021).
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The names that the template uses for itself, and the short name of the
// sample system in infra/live/system.hcl, which starts the names of its
// resources in AWS. The short name belongs to the samples: init replaces it
// with the project name when it removes them.
const (
	templateModule = "github.com/ma-chisuke/go-nextjs-ddd-monorepo"
	templateName   = "go-nextjs-ddd-monorepo"
	templateSystem = "room-booking"
)

// Paths that keep the words of the template:
//   - docs/adr/template/ holds the decisions of the template, checked against
//     docs/adr/template/checksums.txt; a project never edits them (TPL-0001).
//   - tools/init/ is this command, which must keep the names it replaces and
//     the markers it looks for.
//
// Files marked linguist-vendored in .gitattributes are third-party and are
// skipped as well.
var keptPrefixes = []string{"docs/adr/template/", "tools/init/"}

// sampleDirectories lists the paths that belong to the sample bounded
// contexts alone (Facility, Reservation, and Notification): the code under
// backend/ and frontend/, the contracts, the documents, and the units in AWS.
// A file that is partly sample marks its sample parts as regions instead.
var sampleDirectories = []string{
	"backend/cmd/facility",
	"backend/cmd/notification",
	"backend/cmd/reservation",
	"backend/internal/facility",
	"backend/internal/notification",
	"backend/internal/reservation",
	"backend/test/smoke",
	"contracts/events/facility",
	"contracts/events/facility.asyncapi.yaml",
	"contracts/events/notification.asyncapi.yaml",
	"contracts/events/reservation",
	"contracts/events/reservation.asyncapi.yaml",
	"contracts/http/facility.openapi.yaml",
	"contracts/http/reservation.openapi.yaml",
	"docs/contexts/facility",
	"docs/contexts/notification",
	"docs/contexts/reservation",
	"docs/generated/db/facility",
	"docs/generated/db/notification",
	"docs/generated/db/reservation",
	"frontend/e2e/booking.spec.ts",
	"frontend/e2e/retirement.spec.ts",
	"frontend/e2e/rooms.spec.ts",
	"frontend/src/app/_compose",
	"frontend/src/app/reservations",
	"frontend/src/app/rooms",
	"frontend/src/features/facility",
	"frontend/src/features/reservation",
	"frontend/src/lib/api/facility.gen.ts",
	"frontend/src/lib/api/facility.operations.yaml",
	"frontend/src/lib/api/reservation.gen.ts",
	"frontend/src/lib/api/reservation.operations.yaml",
	// The units of the samples, each by its path: a project keeps the units
	// of its own contexts in the same directories. With the samples, the APIs
	// that they may call go too; those of web come from a starter file.
	"infra/callers/facility.gen.json",
	"infra/callers/notification.gen.json",
	"infra/callers/reservation.gen.json",
	"infra/live/_units/contexts/facility.hcl",
	"infra/live/_units/contexts/notification.hcl",
	"infra/live/_units/contexts/reservation.hcl",
	"infra/live/_units/contexts/reservation.jobs.json",
	"infra/live/prd/contexts/facility",
	"infra/live/prd/contexts/notification",
	"infra/live/prd/contexts/reservation",
	"infra/live/stg/contexts/facility",
	"infra/live/stg/contexts/notification",
	"infra/live/stg/contexts/reservation",
	"infra/subscriptions/notification.gen.json",
	"infra/subscriptions/reservation.gen.json",
}

// sampleProblems lists the problems that only a sample context answers with.
// Their pages in docs/problems/ go with the samples. The kinds that every API
// answers with (backend/internal/platform/problem) keep their pages.
var sampleProblems = []string{
	"cancellation-too-late",
	"facility-unavailable",
	"idempotency-key-reused",
	"invalid-cursor",
	"invalid-opening-hours",
	"no-attendees",
	"outside-opening-hours",
	"over-capacity",
	"period-in-past",
	"period-misaligned",
	"period-out-of-order",
	"period-too-long",
	"reservation-cancelled",
	"reservation-not-found",
	"room-already-booked",
	"room-name-taken",
	"room-not-found",
	"room-retired",
	"unknown-room",
	"unknown-time-zone",
}

// templatePaths lists what proves the template itself on the samples, and
// has nothing to prove without them: the self-test of the checks, whose
// cases use the sample contexts as fixtures, and the evaluation's tasks,
// which are changes to the samples, with the records of their runs. The
// machinery of the evaluation stays (evals/run.sh).
var templatePaths = []string{
	"evals/results",
	"evals/tasks",
	"make/selftest.mk",
	"tools/selftest",
}

// repositoryPaths lists what serves the repository of the template alone, and
// no project made from it: the form in which a project sends its feedback on
// the template, and the skill with which the template checks that feedback
// (docs/guides/template-feedback.md). init removes them with the samples and
// with -keep-samples.
var repositoryPaths = []string{
	".claude/skills/triage-feedback",
	".github/ISSUE_TEMPLATE/template-feedback.yml",
}

// samplePaths returns every path that init removes with the samples, by
// path, each with the reason that the report gives.
func samplePaths() []change {
	var paths []change
	for _, dir := range sampleDirectories {
		paths = append(paths, change{path: dir, detail: "removed (sample)"})
	}
	for _, slug := range sampleProblems {
		for _, page := range []string{"docs/problems/" + slug + ".md", "docs/problems/" + slug + ".ja.md"} {
			paths = append(paths, change{path: page, detail: "removed (sample)"})
		}
	}
	for _, file := range templatePaths {
		paths = append(paths, change{path: file, detail: "removed (proves the template on the samples)"})
	}
	slices.SortFunc(paths, func(a, b change) int { return strings.Compare(a.path, b.path) })
	return paths
}

// The markers of a region, and the starter files.
const (
	regionBegin   = "init:remove:begin"
	regionEnd     = "init:remove:end"
	starterDir    = "tools/init/starter"
	starterSuffix = ".starter"
)

// The placeholders of a starter file: the URL of the template, and the commit
// that init runs on, which still holds the samples.
const (
	placeholderURL    = "init:template:url"
	placeholderCommit = "init:template:commit"
)

// templateURL is the URL of the template, and templateLink the autolink of
// Markdown in which a starter writes it. The replacement of the names leaves
// the link alone: elsewhere, such as in the labels of the images, the URL of
// the template becomes that of the project.
const (
	templateURL  = "https://" + templateModule
	templateLink = "<" + templateURL + ">"
)

// markerLine matches a line that holds a marker in a comment and nothing
// else: # and // and -- start a line comment, <!-- --> is a comment of
// Markdown, /* */ one of CSS, and {/* */} one of JSX. Text may follow the
// marker inside the comment.
var markerLine = regexp.MustCompile(`^\s*(?:(?:#|//|--)\s*init:remove:(?:begin|end)\b.*|` +
	`<!--\s*init:remove:(?:begin|end)\b.*-->|/\*\s*init:remove:(?:begin|end)\b.*\*/|` +
	`\{/\*\s*init:remove:(?:begin|end)\b.*\*/\})\s*$`)

const (
	changelogPath    = "CHANGELOG.md"
	manifestPath     = ".github/release-please-manifest.json"
	initialChangelog = "# Changelog\n"
	initialRelease   = "0.0.0"
)

// originPath is the file in which init records the version of the template
// that the repository was made from: the last release of the template, where
// it has one (TPL-0028), the commit that init runs on, the tree of that
// commit, and the day of that commit. A repository that GitHub
// created from the template has a first commit of its own, with the tree of
// a commit of the template, so the tree names the version where the commit
// cannot; where the files changed before init, the day is all that is left
// to go by. init writes the version once, and never rewrites it: a second
// run is on a later commit. `make template-update` writes the file again
// when the repository takes a later version, with the version that it took.
//
// The table [init] holds the arguments of init, each under the name of its
// flag, which the update passes to init again as -<name>=<value>: a string
// in double quotes, or true or false. A later version of init that adds a
// flag records it here, and gives it a default that does what the version
// before did, so that the init of an earlier version needs no new flag.
//
// The table [starter] holds the commit that init wrote into the starter
// files, the one that still holds the samples: the commit that the run which
// removed the samples ran on. The update runs init on commits of the
// template, and puts this commit in the place of theirs, so that the starter
// files of the repository stay as they are. A run that keeps the samples
// writes no starter file, and no table.
const originPath = ".template-origin.toml"

// The tables of originPath, and the line of [init] that says whether the
// samples stay.
const (
	originTable     = "[init]"
	starterTable    = "[starter]"
	keepSamplesLine = "keep-samples = "
)

// origin is the text of originPath. The line of the release is left out
// where the template had none, and the table [starter] where the run writes
// no starter file.
func origin(release string, o options, starters bool) string {
	version := ""
	if release != "" {
		version = "version = \"" + release + "\"\n"
	}
	text := "# Written by `make init`: the version of the template that this repository\n" +
		"# was made from, and the arguments of init. `make template-update` writes it\n" +
		"# again when the repository takes a later version\n" +
		"# (docs/guides/template-update.md). Feedback on the template names the\n" +
		"# version, and leaves out the tables, which name the project\n" +
		"# (docs/guides/template-feedback.md).\n" +
		"url = \"" + templateURL + "\"\n" +
		version +
		"commit = \"" + o.commit + "\"\n" +
		"tree = \"" + o.tree + "\"\n" +
		"date = \"" + o.date + "\"\n" +
		"\n" +
		"# The arguments of init, which the update passes to the init of each version.\n" +
		originTable + "\n" +
		"module = \"" + o.module + "\"\n" +
		"name = \"" + o.name + "\"\n" +
		keepSamplesLine + strconv.FormatBool(o.keepSamples) + "\n"
	if starters {
		text += "\n" + starter(o.commit)
	}
	return text
}

// starter is the table [starter] of originPath.
func starter(commit string) string {
	return "# The commit that the starter files name, which holds the samples.\n" +
		starterTable + "\n" +
		"commit = \"" + commit + "\"\n"
}

// samplesRemoved returns the record of a run that removes the samples, which
// an earlier run kept: the line keep-samples of its table [init] set to
// false, and the table [starter] with the commit of this run. A record of an
// init that recorded no arguments has no such line, and gets the table alone.
func samplesRemoved(record, commit string) string {
	lines := strings.SplitAfter(record, "\n")
	table := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			table = trimmed
			continue
		}
		if table == originTable && strings.HasPrefix(trimmed, keepSamplesLine) {
			lines[i] = keepSamplesLine + "false\n"
		}
	}
	after := strings.Join(lines, "")
	if !slices.Contains(strings.Split(after, "\n"), starterTable) {
		after += "\n" + starter(commit)
	}
	return after
}

// releasePattern is a version as release-please writes it into its manifest.
var releasePattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`)

// released is the last release that the manifest of release-please names for
// the root of the repository: the release of the template at the commit that
// init runs on. It is empty before the first release, and for the 0.0.0
// that init writes into the manifest of a project. plan asks only in the
// repository of the template: the manifest of a project names the releases
// of the project.
func released(manifest string) string {
	versions := map[string]string{}
	if err := json.Unmarshal([]byte(manifest), &versions); err != nil {
		return ""
	}
	version := versions["."]
	if version == initialRelease || !releasePattern.MatchString(version) {
		return ""
	}
	return version
}

var (
	modulePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*\.[a-z]{2,}(/[A-Za-z0-9._~-]+)+$`)
	namePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,213}$`)
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

type options struct {
	dir         string
	module      string
	name        string
	keepSamples bool
	dryRun      bool
	// commit is the full hash of the commit that init runs on, tree the hash
	// of its tree, and date the day of the commit, as the commit records it.
	// All three go into originPath, and the commit fills in
	// init:template:commit in the starters.
	commit string
	tree   string
	date   string
}

// A change is one path that init removed or rewrote, or would in a dry run.
type change struct {
	path   string
	detail string
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("init", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var o options
	flags.StringVar(&o.dir, "C", ".", "the repository to initialize")
	flags.StringVar(&o.module, "module", "", "the Go module path of the project, such as github.com/acme/shop")
	flags.StringVar(&o.name, "name", "", "the project name (default: the last element of -module)")
	flags.BoolVar(&o.keepSamples, "keep-samples", false, "keep the sample bounded contexts of the template")
	flags.BoolVar(&o.dryRun, "dry-run", false, "print what would change, and change nothing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	text, err := initialize(ctx, o)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "init: %v\n", err)
		return 1
	}
	if _, err := io.WriteString(stdout, text); err != nil {
		return 1
	}
	return 0
}

// initialize makes the changes, or only lists them in a dry run, and returns
// the report.
func initialize(ctx context.Context, o options) (string, error) {
	if o.name == "" {
		o.name = path.Base(o.module)
	}
	if !modulePattern.MatchString(o.module) {
		return "", fmt.Errorf("MODULE=%q is not a module path such as github.com/<owner>/<repo>", o.module)
	}
	if !namePattern.MatchString(o.name) {
		return "", fmt.Errorf("NAME=%q must be lowercase letters, digits, '.', '_', or '-'", o.name)
	}

	top, err := git(ctx, o.dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	top = strings.TrimSpace(top)
	status, err := git(ctx, top, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	warning := ""
	if status != "" {
		if !o.dryRun {
			return "", errors.New("the working tree has uncommitted changes; commit or stash them, then run init again")
		}
		warning = "The working tree has uncommitted changes; a real run would refuse to start.\n"
	}
	head, err := git(ctx, top, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	o.commit = strings.TrimSpace(head)
	tree, err := git(ctx, top, "rev-parse", "--verify", "HEAD^{tree}")
	if err != nil {
		return "", err
	}
	o.tree = strings.TrimSpace(tree)
	date, err := git(ctx, top, "show", "--no-patch", "--format=%cs", "HEAD")
	if err != nil {
		return "", err
	}
	o.date = strings.TrimSpace(date)

	root, err := os.OpenRoot(top)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()

	tracked, err := trackedFiles(ctx, top)
	if err != nil {
		return "", err
	}
	p, err := plan(root, o, tracked)
	if err != nil {
		return "", err
	}
	if !o.dryRun {
		if err := p.apply(root); err != nil {
			return "", err
		}
	}
	return warning + report(o, p.changes()), nil
}

// trackedFiles lists the tracked files that are not third-party: the files
// marked linguist-vendored in .gitattributes are left out.
func trackedFiles(ctx context.Context, top string) ([]string, error) {
	listed, err := git(ctx, top, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	files := strings.Split(strings.TrimSuffix(listed, "\x00"), "\x00")
	attributes, err := gitInput(ctx, top, strings.Join(files, "\x00"), "check-attr", "-z", "--stdin", "linguist-vendored")
	if err != nil {
		return nil, err
	}
	// check-attr -z prints <path> NUL <attribute> NUL <value> NUL per path.
	vendored := map[string]bool{}
	fields := strings.Split(attributes, "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		if fields[i+2] == "set" || fields[i+2] == "true" {
			vendored[fields[i]] = true
		}
	}
	return slices.DeleteFunc(files, func(file string) bool { return file == "" || vendored[file] }), nil
}

// kept reports whether init leaves the words of the file alone.
func kept(file string) bool {
	return slices.ContainsFunc(keptPrefixes, func(prefix string) bool { return strings.HasPrefix(file, prefix) })
}

// under reports whether file is dir or lies inside it.
func under(file, dir string) bool {
	return file == dir || strings.HasPrefix(file, dir+"/")
}

// An edit is the new text of one file, and what made it. A file that a
// starter wrote has its placeholders filled in.
type edit struct {
	before, after string
	mode          fs.FileMode
	details       []string
	starter       bool
}

// A work is everything that init does, worked out before it writes anything.
type work struct {
	removed []change
	edits   map[string]*edit
}

// plan reads the files and works out the changes. It writes nothing.
func plan(root *os.Root, o options, tracked []string) (*work, error) {
	w := &work{edits: map[string]*edit{}}
	// What init removed once, it never removes again. A path of these names
	// in a repository that init has initialized is a path of the project: a
	// unit of its own context, or the page of a problem under a slug that a
	// sample had. The record of the version says that init has run, and the
	// starter files go with the samples.
	initialized, err := present(root, originPath)
	if err != nil {
		return nil, err
	}
	samples, err := present(root, starterDir)
	if err != nil {
		return nil, err
	}
	// The files that serve the repository of the template alone tell it
	// apart from a project, also from one that was initialized before init
	// wrote the record of the version.
	template := false
	for _, file := range repositoryPaths {
		found, err := present(root, file)
		if err != nil {
			return nil, err
		}
		template = template || found
	}
	var removals []string
	var paths []change
	if !initialized {
		for _, file := range repositoryPaths {
			paths = append(paths, change{path: file, detail: "removed (serves the repository of the template)"})
		}
	}
	if !o.keepSamples && samples {
		paths = append(paths, samplePaths()...)
	}
	for _, p := range paths {
		if _, err := root.Lstat(p.path); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		removals = append(removals, p.path)
		w.removed = append(w.removed, p)
	}
	removed := func(file string) bool {
		return slices.ContainsFunc(removals, func(dir string) bool { return under(file, dir) })
	}

	// The text of each file that init may rewrite.
	texts := map[string]*edit{}
	for _, file := range tracked {
		if kept(file) || removed(file) {
			continue
		}
		text, mode, ok, err := load(root, file)
		if err != nil {
			return nil, err
		}
		if ok {
			texts[file] = &edit{before: text, after: text, mode: mode}
		}
	}

	if !o.keepSamples {
		if err := cutAll(texts); err != nil {
			return nil, err
		}
		if err := overlay(root, tracked, texts, removed, w); err != nil {
			return nil, err
		}
	}

	replacer := newReplacer(o.module, o.name, o.keepSamples)
	for file, e := range texts {
		if file == changelogPath || file == manifestPath || file == originPath {
			continue
		}
		renamed := replacer.Replace(e.after)
		if renamed != e.after {
			e.details = append(e.details, "renamed "+describeLines(e.after, renamed))
			e.after = renamed
		}
	}
	if err := fillPlaceholders(texts, o.commit); err != nil {
		return nil, err
	}
	if e, ok := texts[changelogPath]; ok && e.after != initialChangelog {
		e.after = initialChangelog
		e.details = append(e.details, "reset")
	}
	release := ""
	if e, ok := texts[manifestPath]; ok {
		if template {
			release = released(e.before)
		}
		reset, err := resetManifest(e.after)
		if err != nil {
			return nil, err
		}
		if reset != e.after {
			e.after = reset
			e.details = append(e.details, "reset to "+initialRelease)
		}
	}
	if err := stampTranslations(root, texts); err != nil {
		return nil, err
	}
	// A run that removes the samples of a repository that kept them says so in
	// the record, whose version stays, and records the commit that the starter
	// files now name: the update then initializes both versions of the
	// template without the samples, as the repository is now.
	if e, ok := texts[originPath]; ok && !o.keepSamples && samples {
		if after := samplesRemoved(e.after, o.commit); after != e.after {
			e.after = after
			e.details = append(e.details, "keep-samples = false: the samples are removed")
		}
	}

	for file, e := range texts {
		if e.after != e.before {
			w.edits[file] = e
		}
	}
	// The record of the version belongs to the run that initializes. A run
	// that changes nothing else is on a repository that was initialized
	// before, and its commit is not the version of the template.
	if len(w.edits) == 0 && len(w.removed) == 0 {
		return w, nil
	}
	if _, err := root.Lstat(originPath); errors.Is(err, fs.ErrNotExist) {
		w.edits[originPath] = &edit{
			after:   origin(release, o, !o.keepSamples && samples),
			mode:    0o644,
			details: []string{"written: the version of the template"},
		}
	} else if err != nil {
		return nil, err
	}
	return w, nil
}

// present reports whether the working tree holds the path.
func present(root *os.Root, file string) (bool, error) {
	if _, err := root.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, nil
}

// load reads a text file of the working tree. A file that is missing, a
// symbolic link, or binary is not text, and ok is false.
func load(root *os.Root, file string) (string, fs.FileMode, bool, error) {
	info, err := root.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		// Deleted in the working tree, or a symbolic link: nothing to rewrite.
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, err
	}
	data, err := root.ReadFile(file)
	if err != nil {
		return "", 0, false, err
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", 0, false, nil // binary
	}
	return string(data), info.Mode().Perm(), true, nil
}

// A regionError lists the markers that do not pair up, one line per marker.
type regionError []string

func (e regionError) Error() string {
	return "the regions to remove are not marked correctly, so nothing was changed:\n" + strings.Join(e, "\n")
}

// cutAll removes the marked regions from every text, or changes none of them
// and returns every marker that does not pair up. The changelog and the
// manifest are reset instead.
func cutAll(texts map[string]*edit) error {
	var findings regionError
	files := make([]string, 0, len(texts))
	for file := range texts {
		if file != changelogPath && file != manifestPath {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	cut := map[string]string{}
	for _, file := range files {
		e := texts[file]
		after, regions, lines, found := cutRegions(file, e.after)
		findings = append(findings, found...)
		if regions > 0 {
			cut[file] = after
			e.details = append(e.details, fmt.Sprintf("removed %d %s in %d sample %s",
				lines, plural(lines, "line", "lines"), regions, plural(regions, "region", "regions")))
		}
	}
	if len(findings) > 0 {
		return findings
	}
	for file, after := range cut {
		texts[file].after = after
	}
	return nil
}

// cutRegions returns text without its marked regions, the number of regions
// and of lines removed, and a finding for each marker that does not pair up.
func cutRegions(file, text string) (string, int, int, []string) {
	var kept strings.Builder
	var findings []string
	finding := func(line int, message string) {
		findings = append(findings, fmt.Sprintf("%s:%d: [init/region] %s", file, line, message))
	}
	begin, regions, removed := 0, 0, 0
	for i, line := range strings.SplitAfter(text, "\n") {
		n := i + 1
		isBegin, isEnd := strings.Contains(line, regionBegin), strings.Contains(line, regionEnd)
		if (isBegin || isEnd) && (isBegin == isEnd || !markerLine.MatchString(strings.TrimRight(line, "\r\n"))) {
			finding(n, "a marker line holds one marker in a comment, and nothing else")
			continue
		}
		switch {
		case isBegin && begin != 0:
			finding(n, fmt.Sprintf("%s inside the region that begins at line %d", regionBegin, begin))
		case isBegin:
			begin = n
		case isEnd && begin == 0:
			finding(n, fmt.Sprintf("%s without an %s before it", regionEnd, regionBegin))
		case isEnd:
			regions++
			removed += n - begin + 1
			begin = 0
		case begin == 0:
			kept.WriteString(line)
		}
	}
	if begin != 0 {
		finding(begin, fmt.Sprintf("%s without an %s after it", regionBegin, regionEnd))
	}
	return kept.String(), regions, removed, findings
}

// overlay writes each starter file over the path that it is named after, and
// removes the directory of the starter files.
func overlay(root *os.Root, tracked []string, texts map[string]*edit, removed func(string) bool, w *work) error {
	found := false
	for _, file := range tracked {
		if !under(file, starterDir) {
			continue
		}
		found = true
		target, ok := strings.CutSuffix(strings.TrimPrefix(file, starterDir+"/"), starterSuffix)
		if !ok || target == "" {
			return fmt.Errorf("%s: the name of a starter file is the path that it replaces, with the suffix %s", file, starterSuffix)
		}
		if kept(target) || removed(target) {
			return fmt.Errorf("%s: init writes no file under %s, and none that it removes", file, target)
		}
		text, _, ok, err := load(root, file)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s: a starter file is a text file", file)
		}
		e, ok := texts[target]
		if !ok {
			e = &edit{mode: 0o644}
			texts[target] = e
		}
		e.after = text
		e.starter = true
		e.details = append(e.details, "written from "+file)
	}
	if found {
		w.removed = append(w.removed, change{path: starterDir, detail: "removed (the starter files are written)"})
	}
	return nil
}

// fillPlaceholders fills in the placeholders of each file that a starter
// wrote: the URL of the template, which a starter writes as an autolink, and
// the commit that init runs on. A placeholder in any other file stays.
func fillPlaceholders(texts map[string]*edit, commit string) error {
	placeholders := strings.NewReplacer(placeholderURL, templateURL, placeholderCommit, commit)
	files := make([]string, 0, len(texts))
	for file, e := range texts {
		if e.starter {
			files = append(files, file)
		}
	}
	slices.Sort(files)
	for _, file := range files {
		e := texts[file]
		if strings.Count(e.after, placeholderURL) != strings.Count(e.after, "<"+placeholderURL+">") {
			return fmt.Errorf("%s/%s%s: a starter writes the URL of the template as an autolink, <%s>, so that a second run leaves it alone",
				starterDir, file, starterSuffix, placeholderURL)
		}
		filled := placeholders.Replace(e.after)
		if filled != e.after {
			e.after = filled
			e.details = append(e.details, "the URL and the commit of the template filled in")
		}
	}
	return nil
}

// newReplacer replaces the module path first, then the name, in one pass,
// and the short name of the sample system with the name unless the samples
// stay. A new value that contains an old one maps to itself and is matched
// first, so that a second run does not replace it again; so does the link to
// the template that a starter file wrote (templateLink).
func newReplacer(module, name string, keepSamples bool) *strings.Replacer {
	olds := []string{templateModule, templateName}
	news := []string{module, name}
	if !keepSamples {
		olds = append(olds, templateSystem)
		news = append(news, name)
	}
	pairs := []string{templateLink, templateLink}
	for _, value := range news {
		if !slices.Contains(olds, value) && !slices.Contains(pairs, value) &&
			slices.ContainsFunc(olds, func(old string) bool { return strings.Contains(value, old) }) {
			pairs = append(pairs, value, value)
		}
	}
	for i, old := range olds {
		pairs = append(pairs, old, news[i])
	}
	return strings.NewReplacer(pairs...)
}

func describeLines(before, after string) string {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	changed := 0
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			changed++
		}
	}
	return fmt.Sprintf("%d %s", changed, plural(changed, "line", "lines"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// resetManifest sets every version in the release-please manifest to 0.0.0.
func resetManifest(text string) (string, error) {
	versions := map[string]string{}
	if err := json.Unmarshal([]byte(text), &versions); err != nil {
		return "", fmt.Errorf("%s: %w", manifestPath, err)
	}
	for key := range versions {
		versions[key] = initialRelease
	}
	reset, err := json.MarshalIndent(versions, "", "  ")
	if err != nil {
		return "", err
	}
	return string(reset) + "\n", nil
}

// markerHead starts the last line of a translation, which names its English
// file and the SHA-256 of the English text that it matches (TPL-0021). The
// package tools/internal/i18n checks the marker and writes it. init cannot
// import that package: init keeps its own files as they are, import paths
// included, and the module path of tools/ changes under it.
const markerHead = "<!-- i18n-source: "

// restamp gives a translation the marker of the English file named source
// (a base name) whose text is content. A translation whose last line is no
// marker is left alone; lint-i18n reports it.
func restamp(text, source, content string) string {
	sum := sha256.Sum256([]byte(content))
	marker := markerHead + source + " sha256:" + hex.EncodeToString(sum[:]) + " -->"
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		if strings.HasPrefix(lines[i], markerHead) {
			lines[i] = marker
		}
		break
	}
	return strings.Join(lines, "\n")
}

// stampTranslations gives each translation whose English file or own text
// changed the marker of the new English text, as `make i18n-stamp` would.
func stampTranslations(root *os.Root, texts map[string]*edit) error {
	for file, e := range texts {
		english, ok := strings.CutSuffix(file, ".ja.md")
		if !ok {
			continue
		}
		english += ".md"
		source, sourceKnown := texts[english]
		if (!sourceKnown || source.after == source.before) && e.after == e.before {
			continue
		}
		var content string
		if sourceKnown {
			content = source.after
		} else {
			text, _, ok, err := load(root, english)
			if err != nil {
				return err
			}
			if !ok {
				continue // An orphan: lint-i18n reports it.
			}
			content = text
		}
		stamped := restamp(e.after, path.Base(english), content)
		if stamped != e.after {
			e.after = stamped
			e.details = append(e.details, "i18n-source marker updated")
		}
	}
	return nil
}

// apply writes the new texts, then removes the samples and the directories
// that they leave empty.
func (w *work) apply(root *os.Root) error {
	for _, c := range w.changes() {
		e, ok := w.edits[c.path]
		if !ok {
			continue
		}
		if dir := path.Dir(c.path); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
		if err := root.WriteFile(c.path, []byte(e.after), e.mode); err != nil {
			return err
		}
	}
	for _, c := range w.removed {
		if err := root.RemoveAll(c.path); err != nil {
			return err
		}
		if err := removeEmptyParents(root, c.path); err != nil {
			return err
		}
	}
	return nil
}

// removeEmptyParents removes the directories above file that are empty now,
// as Git leaves no empty directory behind.
func removeEmptyParents(root *os.Root, file string) error {
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil || len(entries) > 0 {
			return err
		}
		if err := root.Remove(dir); err != nil {
			return err
		}
	}
	return nil
}

// changes lists the removed paths and the rewritten files, by path.
func (w *work) changes() []change {
	changes := slices.Clone(w.removed)
	for file, e := range w.edits {
		changes = append(changes, change{path: file, detail: strings.Join(e.details, "; ")})
	}
	slices.SortFunc(changes, func(a, b change) int { return strings.Compare(a.path, b.path) })
	return changes
}

// nextSteps follows the report of a real run.
var nextSteps = []string{
	"Review the changes: git status, then git diff",
	"Run make setup, then make check.",
	"Set the copyright holder in LICENSE, or choose another license.",
	`Commit: git add --all && git commit --message "chore: initialize from the template"`,
}

func report(o options, changes []change) string {
	var b strings.Builder
	if len(changes) == 0 {
		fmt.Fprintf(&b, "Nothing to change: the repository already uses %s (%s).\n", o.module, o.name)
		return b.String()
	}
	if o.dryRun {
		fmt.Fprintf(&b, "Dry run: init would change these paths for %s (%s). Nothing was written.\n", o.module, o.name)
	} else {
		fmt.Fprintf(&b, "Initialized %s (%s). Changed paths:\n", o.module, o.name)
	}
	width := 0
	for _, c := range changes {
		width = max(width, len(c.path))
	}
	for _, c := range changes {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, c.path, c.detail)
	}
	if !o.dryRun {
		b.WriteString("\nNext:\n")
		for i, step := range nextSteps {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, step)
		}
	}
	return b.String()
}

// git runs git in dir and returns its standard output. Git's variables that
// select a repository (GIT_DIR, GIT_INDEX_FILE, and the others) are dropped,
// so that -C alone decides which repository git works on, even under a Git
// hook.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	return gitInput(ctx, dir, "", args...)
}

func gitInput(ctx context.Context, dir, input string, args ...string) (string, error) {
	//nolint:gosec // The program is always git; its arguments are flags and paths, never a shell string.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(output), nil
}
