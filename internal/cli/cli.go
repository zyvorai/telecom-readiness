// Package cli implements the telecom-readiness command line.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/zyvorai/telecom-readiness/internal/export"
	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
	"github.com/zyvorai/telecom-readiness/internal/rules"
	"github.com/zyvorai/telecom-readiness/internal/suggest"
)

// now is replaced in tests for reproducible exports.
var now = time.Now

func exportDoc(inv *inventory.Inventory, rep report.Report) export.Document {
	return export.Build(inv, rep, export.Generator{Name: "telecom-readiness", Version: Version}, now())
}

func writeExport(path string, inv *inventory.Inventory, rep report.Report) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("writing export: %w", err)
	}
	if err := export.Write(f, exportDoc(inv, rep)); err != nil {
		f.Close()
		return fmt.Errorf("writing export: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("writing export: %w", err)
	}
	return nil
}

// Version is the CLI version.
const Version = "v0.4.0"

// Exit codes.
const (
	ExitOK     = 0
	ExitError  = 1 // inventory unreadable/invalid, output could not be written
	ExitUsage  = 2 // bad command line
	ExitFailOn = 3 // --fail-on threshold reached, or diff --fail-on-regression
)

const usageText = `Zyvor Telecom Readiness

Usage:
  telecom-readiness scan --demo [--out report.json]
  telecom-readiness scan --inventory file.json [--out report.json] [--format text|json|markdown|html|integration]
                         [--export findings.json] [--fail-on blocked|review] [--no-lint]
  telecom-readiness import --from openstack --in servers.json [--hypervisors hypervisors.json] [common flags]
  telecom-readiness import --from vnfd|rvtools|kubevirt|ansible|csv --in file [--in file ...] [common flags]
  telecom-readiness diff [--format text|json|markdown] [--fail-on-regression] old.json new.json
  telecom-readiness rules list | rules show <id> | rules docs
  telecom-readiness serve --inventory file.json [--addr 127.0.0.1:8080]
  telecom-readiness version

Flags for scan:
  --demo               run the built-in sample assessment
  --inventory file     assess an inventory JSON file (see README for the schema)
  --out file           also write the report to file; format follows the extension
                       (.md markdown, .html html, .txt text, anything else JSON)
  --format f           stdout format: text (default), json, markdown, html, or
                       integration (versioned export for GuestKit/Scout/Kairon)
  --export file        also write the integration export to file
  --fail-on level      exit with status 3 when a finding at or above level
                       (blocked or review) exists; useful in CI
  --no-lint            do not warn about unknown inventory fields

Common flags for import:
  --from f             openstack, vnfd, rvtools, kubevirt, ansible or csv
  --in file            source file (repeatable except for openstack)
  --hypervisors file   optional OpenStack hypervisor export
  --estate name        estate name for the generated inventory
  --merge file         add imported hosts/VNFs to an existing inventory
  --out file           write the inventory here (default stdout)

diff compares two inventories or two report JSON files (any mix) rule by rule.

Exit status: 0 ok, 1 error, 2 usage, 3 --fail-on threshold / regression.
`

var commands = []string{"scan", "import", "diff", "rules", "serve", "version", "help"}

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprint(stderr, usageText)
		return ExitUsage
	}
	switch args[0] {
	case "scan":
		return runScan(args[1:], stdout, stderr)
	case "import":
		return runImport(args[1:], stdout, stderr)
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "rules":
		return runRules(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "version", "--version":
		fmt.Fprintf(stdout, "telecom-readiness %s\n", Version)
		return ExitOK
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return ExitOK
	}
	fmt.Fprintf(stderr, "error: unknown command %q%s\n\n%s", args[0], suggest.Hint(args[0], commands), usageText)
	return ExitUsage
}

// parseFlags parses fs, turning "flag provided but not defined" into a
// message with a did-you-mean hint. ok is false when the caller should
// return code.
func parseFlags(fs *flag.FlagSet, args []string, stderr io.Writer) (code int, ok bool) {
	var names []string
	fs.VisitAll(func(f *flag.Flag) { names = append(names, f.Name) })
	fs.SetOutput(io.Discard)
	err := fs.Parse(args)
	fs.SetOutput(stderr)
	switch {
	case err == nil:
		return 0, true
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprintf(stderr, "Usage of %s:\n", fs.Name())
		fs.PrintDefaults()
		return ExitOK, false
	}
	msg := err.Error()
	if name, found := strings.CutPrefix(msg, "flag provided but not defined: -"); found {
		msg = fmt.Sprintf("unknown flag --%s for %s%s", name, fs.Name(), suggestFlag(name, names))
	}
	fmt.Fprintf(stderr, "error: %s\n\n%s", msg, usageText)
	return ExitUsage, false
}

func suggestFlag(name string, names []string) string {
	if c := suggest.Closest(name, names); c != "" {
		return " (did you mean --" + c + "?)"
	}
	return ""
}

func runScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	demo := fs.Bool("demo", false, "run demo assessment")
	invPath := fs.String("inventory", "", "path to inventory JSON")
	out := fs.String("out", "", "write report JSON to file")
	format := fs.String("format", "text", "stdout format: text, json, markdown, html or integration")
	exportPath := fs.String("export", "", "write the integration export to file")
	failOn := fs.String("fail-on", "", "exit 3 when a finding of this severity or worse exists: blocked or review")
	noLint := fs.Bool("no-lint", false, "do not warn about unknown inventory fields")
	if code, ok := parseFlags(fs, args, stderr); !ok {
		return code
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
	}
	integration := strings.EqualFold(strings.TrimSpace(*format), "integration")
	outFormat := report.FormatJSON
	if !integration {
		var err error
		if outFormat, err = report.ParseFormat(*format); err != nil {
			return usageErr(strings.Replace(err.Error(), "or html)", "html or integration)", 1))
		}
	}
	if *demo && (integration || *exportPath != "") {
		return usageErr("the integration export needs --inventory (the demo has no inventory)")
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
	var inv *inventory.Inventory
	if *demo {
		rep = report.Demo()
	} else {
		var warnings []string
		var err error
		inv, warnings, err = inventory.LoadWithWarnings(*invPath)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		if !*noLint {
			for _, w := range warnings {
				fmt.Fprintf(stderr, "warning: %s\n", w)
			}
		}
		rep = rules.Build(inv, *invPath)
	}
	if *exportPath != "" {
		if err := writeExport(*exportPath, inv, rep); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		fmt.Fprintf(stderr, "Integration export written to %s\n", *exportPath)
	}

	if *out != "" {
		if err := report.WriteFile(*out, rep); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		// Keep stdout clean for machine-readable formats.
		if outFormat == report.FormatText && !integration {
			fmt.Fprintf(stdout, "Report written to %s\n", *out)
		} else {
			fmt.Fprintf(stderr, "Report written to %s\n", *out)
		}
	}

	if integration {
		if err := export.Write(stdout, exportDoc(inv, rep)); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
	} else if err := report.Render(stdout, rep, outFormat); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}

	if threshold != "" && rep.Worst().Rank() >= threshold.Rank() {
		return ExitFailOn
	}
	return ExitOK
}
