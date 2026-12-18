// Command edges writes the map of the edges between the bounded contexts,
// docs/generated/edges.md (TPL-0033): who calls which operations of which
// API, from the list of the operations of each client, and who receives
// which versions of which events from whom, from the AsyncAPI documents. The
// rules are in package tools/internal/edges.
//
// Usage:
//
//	edges [-root dir] gen
//	edges [-root dir] gen-check
//
// gen writes the map. gen-check writes nothing, and reports a map that is
// missing or differs from what gen would write.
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

	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/edges"
	"github.com/ma-chisuke/go-nextjs-ddd-monorepo/tools/internal/finding"
)

const usage = "usage: edges [-root dir] <command>\n" +
	"\n" +
	"commands:\n" +
	"  gen        write the map of the edges between the contexts\n" +
	"  gen-check  report a map that differs from what gen writes\n"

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
	flags := flag.NewFlagSet("edges", flag.ContinueOnError)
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
	if command != "gen" && command != "gen-check" {
		_, _ = fmt.Fprintf(stderr, "edges: unknown command %q\n%s", command, usage)
		return exitError
	}
	findings, err := execute(command, *rootDir)
	if err == nil {
		err = finding.Write(stdout, findings)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "edges: %s: %v\n", command, err)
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
	if command == "gen" {
		return nil, edges.Generate(root)
	}
	return edges.Stale(root.FS())
}
