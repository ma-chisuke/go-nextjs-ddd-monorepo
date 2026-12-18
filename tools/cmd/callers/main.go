// Command callers checks who may call the API of each bounded context, and
// writes it where the code of the API and the infrastructure read it
// (TPL-0033). The API document
// of a context, contracts/http/<context>.openapi.yaml, names its callers in
// x-callers, and each client of an API lists the operations that its caller
// calls. The rules are in package tools/internal/callers, and
// docs/guides/add-a-context.md describes them.
//
// Usage:
//
//	callers [-root dir] lint
//	callers [-root dir] clients
//	callers [-root dir] gen
//	callers [-root dir] gen-check
//	callers [-root dir] operations
//
// lint checks the list of callers of every API document. clients checks that
// the lists agree with the clients of the APIs: the generated clients of the
// contexts, and the imports of the generated types in the frontend; and that
// the list of the operations of each client names operations of the
// document. gen writes the list of each API into the code of its context,
// and the APIs that web and each context may call into
// infra/callers/<caller>.gen.json, from which the unit of the caller creates
// the rules of the security groups for those calls; gen-check writes
// nothing, and reports each file that differs from what gen would write. operations prints each operation that a list names, one
// line each: the caller, the API, and the operationId, separated by spaces;
// tools/scripts/gen-frontend.sh cuts the API documents down to those of web.
//
// Findings go to stdout. The exit status is 0 without findings, 1 with
// findings, and 2 on a usage or I/O error.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/callers"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

const usage = "usage: callers [-root dir] <command>\n" +
	"\n" +
	"commands:\n" +
	"  lint       check the list of callers, x-callers, of every API document\n" +
	"  clients    check that the callers that each API document names and the clients of the API agree\n" +
	"  gen        write the list of callers of each API into the code of its context,\n" +
	"             and the APIs that each caller may call into infra/callers/\n" +
	"  gen-check  report the files that differ from what gen writes\n" +
	"  operations print the operations that each client lists: caller, API, operationId\n"

// Exit statuses.
const (
	exitOK       = 0
	exitFindings = 1
	exitError    = 2
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one command and returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("callers", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = io.WriteString(stderr, usage) }
	rootDir := flags.String("root", ".", "the root of the repository")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitError
	}
	command := strings.Join(flags.Args(), " ")
	switch command {
	case "lint", "clients", "gen", "gen-check":
	case "operations":
		if err := operations(stdout, *rootDir); err != nil {
			_, _ = fmt.Fprintf(stderr, "callers: %s: %v\n", command, err)
			return exitError
		}
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "callers: unknown command %q\n%s", command, usage)
		return exitError
	}

	findings, err := execute(command, *rootDir)
	if err == nil {
		err = finding.Write(stdout, findings)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "callers: %s: %v\n", command, err)
		return exitError
	}
	if len(findings) > 0 {
		return exitFindings
	}
	return exitOK
}

// execute runs a valid command.
func execute(command, rootDir string) ([]finding.Finding, error) {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return nil, err
	}
	// Closing a directory that was only read and written through cannot lose
	// data.
	defer func() { _ = root.Close() }()
	switch command {
	case "lint":
		return callers.Lint(root.FS())
	case "clients":
		return callers.Clients(root.FS())
	case "gen":
		return callers.Generate(root)
	}
	return callers.Stale(root.FS())
}

// operations prints each operation that a list of a client names, as
// "<caller> <api> <operationId>", in the order of the lists and of their
// entries. A list that cannot be read prints nothing; clients reports it.
func operations(w io.Writer, rootDir string) error {
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return err
	}
	// Closing a directory that was only read cannot lose data.
	defer func() { _ = root.Close() }()
	lists, err := callers.Lists(root.FS())
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range lists {
		for _, id := range l.IDs() {
			fmt.Fprintf(&b, "%s %s %s\n", l.Caller, l.API, id)
		}
	}
	_, err = io.WriteString(w, b.String())
	return err
}
