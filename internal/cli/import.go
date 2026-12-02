package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zyvorai/telecom-readiness/internal/importer"
	"github.com/zyvorai/telecom-readiness/internal/inventory"
)

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func runImport(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	from := fs.String("from", "", "source format: openstack or vnfd")
	var ins multiFlag
	fs.Var(&ins, "in", "source file (repeatable for vnfd)")
	hyp := fs.String("hypervisors", "", "OpenStack hypervisor export (optional)")
	estate := fs.String("estate", "", "estate name")
	merge := fs.String("merge", "", "existing inventory to merge into")
	out := fs.String("out", "", "output inventory file (default stdout)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return ExitOK
		}
		return ExitUsage
	}
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "error: %s\n\n%s", msg, usageText)
		return ExitUsage
	}
	if fs.NArg() > 0 {
		return usageErr(fmt.Sprintf("unexpected argument %q", fs.Arg(0)))
	}
	if len(ins) == 0 {
		return usageErr("import needs --in")
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitError
	}

	var inv *inventory.Inventory
	var warnings []string
	switch strings.ToLower(*from) {
	case "openstack":
		if len(ins) != 1 {
			return usageErr("--from openstack takes exactly one --in (the server export)")
		}
		servers, err := os.ReadFile(ins[0])
		if err != nil {
			return fail(err)
		}
		var hv []byte
		if *hyp != "" {
			if hv, err = os.ReadFile(*hyp); err != nil {
				return fail(err)
			}
		}
		name := *estate
		if name == "" {
			name = "openstack-import"
		}
		inv, warnings, err = importer.OpenStack(name, servers, hv)
		if err != nil {
			return fail(fmt.Errorf("%s: %w", ins[0], err))
		}
	case "vnfd":
		if *hyp != "" {
			return usageErr("--hypervisors only applies to --from openstack")
		}
		name := *estate
		if name == "" {
			name = "vnfd-import"
		}
		inv = &inventory.Inventory{SchemaVersion: inventory.SchemaVersion, Estate: name}
		for _, path := range ins {
			data, err := os.ReadFile(path)
			if err != nil {
				return fail(err)
			}
			vnfs, w, err := importer.VNFD(data)
			if err != nil {
				return fail(fmt.Errorf("%s: %w", path, err))
			}
			inv.VNFs = append(inv.VNFs, vnfs...)
			warnings = append(warnings, w...)
		}
	case "":
		return usageErr("import needs --from openstack or --from vnfd")
	default:
		return usageErr(fmt.Sprintf("unknown --from %q (want openstack or vnfd)", *from))
	}

	if *merge != "" {
		base, err := inventory.Load(*merge)
		if err != nil {
			return fail(err)
		}
		w, err := mergeInto(base, inv, *estate)
		if err != nil {
			return fail(err)
		}
		warnings = append(warnings, w...)
		inv = base
	}
	if err := inv.Validate(); err != nil {
		return fail(fmt.Errorf("imported inventory is invalid: %w", err))
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}

	if inv.Hosts == nil {
		inv.Hosts = []inventory.Host{}
	}
	if inv.VNFs == nil {
		inv.VNFs = []inventory.VNF{}
	}
	if inv.Storage == nil {
		inv.Storage = []inventory.Storage{}
	}
	data, err := json.MarshalIndent(inv, "", "  ")
	if err != nil {
		return fail(fmt.Errorf("encoding inventory: %w", err))
	}
	data = append(data, '\n')
	if *out == "" {
		if _, err := stdout.Write(data); err != nil {
			return fail(err)
		}
		return ExitOK
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return fail(fmt.Errorf("writing inventory: %w", err))
	}
	fmt.Fprintf(stderr, "Inventory written to %s (%d host(s), %d VNF(s))\n", *out, len(inv.Hosts), len(inv.VNFs))
	return ExitOK
}

// mergeInto adds imported hosts and VNFs to base. Hosts already in base are
// kept as-is (base wins); a VNF name collision is an error.
func mergeInto(base, imp *inventory.Inventory, estate string) ([]string, error) {
	var warnings []string
	if estate != "" {
		base.Estate = estate
	}
	hosts := map[string]bool{}
	for _, h := range base.Hosts {
		hosts[h.Name] = true
	}
	for _, h := range imp.Hosts {
		if hosts[h.Name] {
			warnings = append(warnings, fmt.Sprintf("host %q already in base inventory; kept base entry", h.Name))
			continue
		}
		base.Hosts = append(base.Hosts, h)
	}
	vnfs := map[string]bool{}
	for _, v := range base.VNFs {
		vnfs[v.Name] = true
	}
	for _, v := range imp.VNFs {
		if vnfs[v.Name] {
			return nil, fmt.Errorf("VNF %q exists in both the base inventory and the import", v.Name)
		}
		base.VNFs = append(base.VNFs, v)
	}
	return warnings, nil
}
