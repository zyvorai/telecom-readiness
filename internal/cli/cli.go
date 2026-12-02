// Package cli implements the telecom-readiness command line.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
	"github.com/zyvorai/telecom-readiness/internal/rules"
)

// Version is the CLI version.
const Version = "v0.2.0"

// Exit codes.
const (
	ExitOK     = 0
	ExitError  = 1 // inventory unreadable/invalid, output could not be written
	ExitUsage  = 2 // bad command line
	ExitFailOn = 3 // --fail-on threshold reached
)

const usageText = `Zyvor Telecom Readiness

Usage:
  telecom-readiness scan --demo [--out report.json]
  telecom-readiness scan --inventory file.json [--out report.json] [--format text|json] [--fail-on blocked|review]
  telecom-readiness version

Flags for scan:
  --demo               run the built-in sample assessment
  --inventory file     assess an inventory JSON file (see README for the schema)
  --out file           also write the report as JSON to file
  --format text|json   stdout format (default text)
  --fail-on level      exit with status 3 when a finding at or above level
                       (blocked or review) exists; useful in CI

Exit status: 0 ok, 1 error, 2 usage, 3 --fail-on threshold reached.
`

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usageText)
		return ExitUsage
	}
	switch args[0] {
	case "scan":
		return runScan(args[1:], stdout, stderr)
	case "version", "--version":
		fmt.Fprintf(stdout, "telecom-readiness %s\n", Version)
		return ExitOK
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return ExitOK
	}
	fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usageText)
	return ExitUsage
}

func runScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	demo := fs.Bool("demo", false, "run demo assessment")
	invPath := fs.String("inventory", "", "path to inventory JSON")
	out := fs.String("out", "", "write report JSON to file")
	format := fs.String("format", "text", "stdout format: text or json")
	failOn := fs.String("fail-on", "", "exit 3 when a finding of this severity or worse exists: blocked or review")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "error: %s\n\n%s", msg, usageText)
		return ExitUsage
	}
	switch {
	case fs.NArg() > 0:
		return usageErr(fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	case *demo && *invPath != "":
		return usageErr("--demo and --inventory are mutually exclusive")
	case !*demo && *invPath == "":
		return usageErr("scan needs --demo or --inventory")
	case *format != "text" && *format != "json":
		return usageErr(fmt.Sprintf("unknown --format %q (want text or json)", *format))
	}
	var threshold report.Severity
	switch strings.ToLower(*failOn) {
	case "":
	case "blocked":
		threshold = report.Blocked
	case "review":
		threshold = report.Review
	default:
		return usageErr(fmt.Sprintf("unknown --fail-on %q (want blocked or review)", *failOn))
	}

	var rep report.Report
	if *demo {
		rep = report.Demo()
	} else {
		inv, err := inventory.Load(*invPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		rep = rules.Build(inv, *invPath)
	}

	if *out != "" {
		if err := report.WriteFile(*out, rep); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		// Keep stdout clean for --format json.
		if *format == "json" {
			fmt.Fprintf(stderr, "Report written to %s\n", *out)
		} else {
			fmt.Fprintf(stdout, "Report written to %s\n", *out)
		}
	}

	if *format == "json" {
		data, err := report.JSON(rep)
		if err != nil {
			fmt.Fprintf(stderr, "error: encoding report: %v\n", err)
			return ExitError
		}
		fmt.Fprintf(stdout, "%s\n", data)
	} else {
		report.WriteText(stdout, rep)
	}

	if threshold != "" && rep.Worst().Rank() >= threshold.Rank() {
		return ExitFailOn
	}
	return ExitOK
}
