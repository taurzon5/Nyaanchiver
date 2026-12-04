# 217. The CLI runs on urfave/cli v3 but keeps v2's help, local flags and usage errors

**Location:** `src/cmd/cli/help.go` — `keepV2Behavior` (every flag `Local`), the v2 help templates
set in `init`, `v2FlagString` (the `FlagStringer`), `usageError` / `v2FlagError` (the
`OnUsageError` of every command), the `--version`-only `VersionFlag`; `src/cmd/cli/args.go` —
`reorderInterspersedFlags` and its `--` rule. Tests: `help_test.go`, `args_test.go`.

**What it looks like:** a v3 CLI that rebuilds v2: custom templates, a flag stringer, regexes that
rewrite v3's flag errors into v2's words, and a walk that marks every flag local and panics on a
flag type it doesn't know.

**Why it's right:** the user asked on 2026-12-02 to move to urfave/cli v3 (the dependency upgrades checklist,
O1), and the CLI's output is an interface: agents and scripts read `--help`, `--json` and exit codes,
and `docs/guides/cli.md` quotes them. v3 changed four of them by default: parent flags became
persistent (`animes add 5 --type x` was accepted, and every subcommand listed its parents' flags
under GLOBAL OPTIONS), the help templates, the flag lines (`string` instead of `value`, no
`(default: false)`), and flag-parse errors (stderr instead of stdout, new wording). With
`help.go`, the 139 help pages of the whole command tree are byte-identical to v2's, and about 75
edge cases (bad flags, unknown commands, `--`, env endpoint, `--json` errors, missing `--yes`)
match on stdout, stderr and exit code, measured against a v2 build of master. Two differences were
kept: `help animes` now prints the full help (v2's cut-down one was a bug,
[#109](109-flags-after-positionals-are-reordered-before.md)), and a dash-number token outside `--`
(`progress -1`) is read as a positional, so the command's own error answers instead of "flag
provided but not defined" (exit 1 either way; v3 has no hook for it).

**Don't "fix" by:**
- Dropping `keepV2Behavior`: subcommands accept their parents' flags and help lists them twice.
- Going back to v3's default templates, flag lines or stderr usage errors: the help pages and the
  documented output change.
- Adding a flag of a new type (`IntSliceFlag`, `DurationFlag`, ...) without adding it to
  `keepV2Behavior`'s type switch: it panics on purpose, so every CLI run and every CLI test fails
  at once instead of a flag silently turning persistent. Today it handles Bool, String, Int, Float
  and StringSlice.
- Bumping urfave/cli without rerunning the CLI tests: `v2FlagError`'s regexes match v3.14's exact
  error text and break silently on a wording change (the tests in `help_test.go` catch it).
