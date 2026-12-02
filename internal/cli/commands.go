package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/zyvorai/telecom-readiness/internal/export"
	"github.com/zyvorai/telecom-readiness/internal/inventory"
	"github.com/zyvorai/telecom-readiness/internal/report"
	"github.com/zyvorai/telecom-readiness/internal/rules"
	"github.com/zyvorai/telecom-readiness/internal/suggest"
)

// parseInterleaved parses flags that may appear before, between or after
// positional arguments, returning the positionals.
func parseInterleaved(fs *flag.FlagSet, args []string, stderr io.Writer) ([]string, int, bool) {
	var pos []string
	for {
		if code, ok := parseFlags(fs, args, stderr); !ok {
			return nil, code, false
		}
		if fs.NArg() == 0 {
			return pos, 0, true
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// loadAssessment reads either a report JSON (has "findings" and "score") or
// an inventory, which is assessed.
func loadAssessment(path string) (report.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return report.Report{}, err
	}
	var probe map[string]json.RawMessage
	if json.Unmarshal(data, &probe) == nil {
		_, hasFindings := probe["findings"]
		_, hasScore := probe["score"]
		if hasFindings && hasScore {
			var r report.Report
			if err := json.Unmarshal(data, &r); err != nil {
				return report.Report{}, fmt.Errorf("%s: invalid report JSON: %w", path, err)
			}
			return r, nil
		}
	}
	inv, err := inventory.Parse(bytes.NewReader(data))
	if err != nil {
		return report.Report{}, fmt.Errorf("%s: %w", path, err)
	}
	return rules.Build(inv, path), nil
}

func runDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	format := fs.String("format", "text", "output format: text, json or markdown")
	failReg := fs.Bool("fail-on-regression", false, "exit 3 when the new assessment is worse (lower score or a rule got worse)")
	pos, code, ok := parseInterleaved(fs, args, stderr)
	if !ok {
		return code
	}
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "error: %s\n\n%s", msg, usageText)
		return ExitUsage
	}
	if len(pos) != 2 {
		return usageErr(fmt.Sprintf("diff needs exactly two files (old and new), got %d", len(pos)))
	}
	f, err := report.ParseFormat(*format)
	if err != nil || f == report.FormatHTML {
		return usageErr(fmt.Sprintf("unknown diff --format %q (want text, json or markdown)", *format))
	}
	old, err := loadAssessment(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}
	cur, err := loadAssessment(pos[1])
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}
	d := report.Compare(old, cur)
	if err := report.RenderDiff(stdout, d, f); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}
	if *failReg && d.Regression() {
		return ExitFailOn
	}
	return ExitOK
}

func runRules(args []string, stdout, stderr io.Writer) int {
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "error: %s\n\n%s", msg, usageText)
		return ExitUsage
	}
	if len(args) == 0 {
		return usageErr("rules needs a subcommand: list, show <id> or docs")
	}
	switch args[0] {
	case "list":
		if len(args) > 1 {
			return usageErr("rules list takes no arguments")
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tCATEGORY\tCAN BLOCK\tTITLE")
		for _, r := range rules.Catalog() {
			blocks := "yes"
			if r.Blocked == "" {
				blocks = "no"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, r.Category, blocks, r.Title)
		}
		tw.Flush()
		return ExitOK
	case "show":
		if len(args) != 2 {
			return usageErr("rules show needs exactly one rule ID")
		}
		r, ok := rules.Lookup(args[1])
		if !ok {
			var ids []string
			for _, r := range rules.Catalog() {
				ids = append(ids, r.ID)
			}
			fmt.Fprintf(stderr, "error: unknown rule %q%s; run `telecom-readiness rules list`\n", args[1], suggest.Hint(args[1], ids))
			return ExitError
		}
		rules.WriteRuleText(stdout, r)
		return ExitOK
	case "docs":
		if err := rules.WriteCatalogMarkdown(stdout); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
		return ExitOK
	}
	return usageErr(fmt.Sprintf("unknown rules subcommand %q%s (want list, show or docs)", args[0], suggest.Hint(args[0], []string{"list", "show", "docs"})))
}

// NewHandler serves the assessment of the inventory at path. The inventory is
// re-read and re-assessed on every request, so edits show up on reload.
func NewHandler(path string) http.Handler {
	mux := http.NewServeMux()
	assess := func(w http.ResponseWriter) (*inventory.Inventory, report.Report, bool) {
		inv, err := inventory.Load(path)
		if err != nil {
			http.Error(w, "inventory error: "+err.Error(), http.StatusInternalServerError)
			return nil, report.Report{}, false
		}
		return inv, rules.Build(inv, path), true
	}
	page := func(format, ctype string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			inv, rep, ok := assess(w)
			if !ok {
				return
			}
			var buf bytes.Buffer
			var err error
			if format == "integration" {
				err = export.Write(&buf, exportDoc(inv, rep))
			} else {
				err = report.Render(&buf, rep, format)
			}
			if err != nil {
				http.Error(w, html.EscapeString(err.Error()), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", ctype)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Write(buf.Bytes())
		}
	}
	mux.HandleFunc("/report.json", page(report.FormatJSON, "application/json"))
	mux.HandleFunc("/report.md", page(report.FormatMarkdown, "text/markdown; charset=utf-8"))
	mux.HandleFunc("/report.txt", page(report.FormatText, "text/plain; charset=utf-8"))
	mux.HandleFunc("/export.json", page("integration", "application/json"))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	root := page(report.FormatHTML, "text/html; charset=utf-8")
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		root(w, r)
	})
	return mux
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	invPath := fs.String("inventory", "", "inventory JSON to serve")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address (use 0.0.0.0:PORT to expose it; there is no authentication)")
	if code, ok := parseFlags(fs, args, stderr); !ok {
		return code
	}
	if fs.NArg() > 0 || *invPath == "" {
		fmt.Fprintf(stderr, "error: serve needs --inventory and no other arguments\n\n%s", usageText)
		return ExitUsage
	}
	if _, err := inventory.Load(*invPath); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, ln, *invPath, stdout, stderr)
}

// serve runs the dashboard on ln until ctx is cancelled.
func serve(ctx context.Context, ln net.Listener, path string, stdout, stderr io.Writer) int {
	srv := &http.Server{Handler: NewHandler(path), ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 60 * time.Second}
	fmt.Fprintf(stdout, "Serving %s on http://%s/ (report.json, report.md, report.txt, export.json); Ctrl-C to stop\n", path, ln.Addr())
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return ExitError
		}
	}
	return ExitOK
}
