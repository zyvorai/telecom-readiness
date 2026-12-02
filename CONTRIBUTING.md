# Contributing to telecom-readiness

Thanks for helping. Bug reports, new rules, importers and docs fixes are all welcome.

## Ground rules

- **Missing data is Review, never Ready.** A rule that can't see the data it
  needs must say so ("not reported") and return Review. Only return Ready when
  the inventory positively shows the requirement is met.
- **Blocked only for hard blockers**, preferably scoped with
  `gapSeverity(host)` so a shortfall is Blocked on URLLC-critical hosts and
  Review elsewhere.
- **Backward compatibility.** Inventory and report JSON only gain *optional*
  fields. Never rename, remove or change the meaning of a field. New inventory
  fields are pointers (`*int`, `*bool`, `*string`) or omitempty so "absent" is
  distinguishable from "zero/false".
- **`--demo` output must not change** (a test compares it byte for byte).
- **Importers map only what the source really contains.** Don't guess or fill
  defaults; leave a field unreported and let the rules flag it. Document what
  each importer maps and what it can't.
- **Standard library first.** The only third-party dependency is
  `gopkg.in/yaml.v3`. Ask in an issue before adding another.

## Setup

Go 1.22 or later.

```bash
make check            # gofmt, go vet, go test
make race             # go test -race ./...
make bench            # benchmarks
make docs             # regenerate docs/rules.md
```

Without make: `gofmt -l . && go vet ./... && go test ./... && go test -race ./...`.

## Adding a rule

1. Pick a group in `internal/rules` (or add a file) and write the check as a
   function on the read-only rule context. Use the context maps
   (`vnfsByHost`, `vnfByName`, `storageByName`, `sliceVNFs`, ...) rather than
   nested loops: rules run on estates with thousands of hosts, and groups run
   in parallel, so **never mutate the context or the inventory**.
2. Declare a `spec` with a new, unique ID (`area-NNN`), category, titles and
   remediation, and emit one finding with `check.flag(...)` per offender.
   Use `estateWide` for findings that don't belong to one entity.
3. Add a `RuleInfo` entry in `internal/rules/catalog.go`: Ready / Review /
   Blocked conditions, inputs and an example. Run `make docs`
   (`go run . rules docs > docs/rules.md`). `catalog_test.go` fails if the
   catalog, the emitted IDs/categories or `docs/rules.md` drift apart.
4. If the rule reads new inventory fields, add them to
   `internal/inventory/types.go` (optional, documented), validate them in
   `validate_ext.go`, add them to the README field reference, and extend
   `goodHost` / `goodVNF` / `goodInventory` in `rules_test.go` so the "all
   Ready" test keeps passing.
5. Write table tests covering Ready, every Review reason, Blocked, and the
   "not reported" case (see `rules_v4_test.go`).
6. Add a row to the README rules table. If remediation can be automated, add
   a task tagged with the rule ID to `examples/ansible/remediate-host.yml`
   (`playbook_test.go` checks tags are real rule IDs).

## Adding an importer

1. Add `internal/importer/<name>.go` with a function returning
   `(*inventory.Inventory, []string /* warnings */, error)`. Put the mapping in
   the doc comment.
2. Return errors that name the file, line or object; turn recoverable
   problems (skipped rows, ambiguous values) into warnings.
3. Register the format in `internal/cli/import.go` (`importFormats`) so
   `--from` suggestions and usage text include it.
4. Add a small, realistic example under `examples/<name>/` and tests for
   every accepted input shape and edge case.
5. Document it in the README "Importing existing data" section, including
   limitations.

## Commits and pull requests

- Keep commits focused; write the message in the imperative ("Add slice-002 VLAN overlap check").
- Run `make check` and `make race` before pushing.
- Describe how you tested, and paste before/after output when a report changes.

## Reporting bugs

Open an issue with the command, the (redacted) inventory that triggers it,
the output you got and what you expected.
