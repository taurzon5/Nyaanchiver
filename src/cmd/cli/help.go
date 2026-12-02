package main

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/urfave/cli/v3"
)

// The CLI moved from urfave/cli v2 to v3 without changing what the user sees. v3 changed four
// things this file puts back: flags are persistent (a parent's flags are accepted by, and listed
// under GLOBAL OPTIONS of, every subcommand), the help templates (`[options]`, no `help, h` in a
// command's list), the flag line (the type as placeholder, no `(default: false)`), and how a
// flag-parse error is printed.

func init() {
	// --verbose takes -v; version stays on --version (urfave's default -v would collide).
	// HideDefault is left off: v2 printed "(default: false)" after it.
	cli.VersionFlag = &cli.BoolFlag{Name: "version", Usage: "print the version", Local: true}
	cli.FlagStringer = v2FlagString
	cli.RootCommandHelpTemplate = rootHelpTemplate
	cli.CommandHelpTemplate = commandHelpTemplate
	cli.SubcommandHelpTemplate = subcommandHelpTemplate
}

// keepV2Behavior walks cmd and its subcommands. Every flag becomes local: it belongs to the command
// that declares it, as in v2 (a global flag typed after a command still works because
// reorderInterspersedFlags moves it to the front). Every command reports a flag-parse error as v2
// did (usageError).
func keepV2Behavior(cmd *cli.Command) {
	cmd.OnUsageError = usageError
	for _, f := range cmd.Flags {
		switch f := f.(type) {
		case *cli.BoolFlag:
			f.Local = true
		case *cli.StringFlag:
			f.Local = true
		case *cli.IntFlag:
			f.Local = true
		case *cli.FloatFlag:
			f.Local = true
		case *cli.StringSliceFlag:
			f.Local = true
		default:
			panic(fmt.Sprintf("keepV2Behavior: flag type %T is not handled", f))
		}
	}
	for _, sub := range cmd.Commands {
		keepV2Behavior(sub)
	}
}

// usageError prints a flag-parse error as v2 did: "Incorrect Usage" on stdout (v3 writes it to
// stderr), then the command's help, with the error worded as v2 worded it.
func usageError(_ context.Context, cmd *cli.Command, err error, isSubcommand bool) error {
	err = v2FlagError(cmd, err)
	fmt.Fprintf(cmd.Root().Writer, "Incorrect Usage: %s\n\n", err)
	if isSubcommand {
		_ = cli.ShowSubcommandHelp(cmd)
	} else {
		_ = cli.ShowRootCommandHelp(cmd)
	}
	return err
}

var (
	v3InvalidValue = regexp.MustCompile(`^invalid value (".*") for flag -(\S+): (?:strconv\.Parse\w+: parsing ".*": )?(invalid syntax|value out of range|parse error)$`)
	v3NeedsValue   = regexp.MustCompile(`^flag needs an argument: -+(.*)$`)
)

// v2FlagError words v3's flag errors as Go's flag package, which v2 parsed with, did: "parse
// error" instead of the strconv detail, "invalid boolean value" for a bool, one dash before the
// flag's name.
func v2FlagError(cmd *cli.Command, err error) error {
	msg := err.Error()
	if m := v3InvalidValue.FindStringSubmatch(msg); m != nil {
		reason := "parse error"
		if m[3] == "value out of range" {
			reason = m[3]
		}
		if _, isBool := flagNamed(cmd, m[2]).(*cli.BoolFlag); isBool {
			return fmt.Errorf("invalid boolean value %s for -%s: %s", m[1], m[2], reason)
		}
		return fmt.Errorf("invalid value %s for flag -%s: %s", m[1], m[2], reason)
	}
	if m := v3NeedsValue.FindStringSubmatch(msg); m != nil {
		return fmt.Errorf("flag needs an argument: -%s", m[1])
	}
	return err
}

func flagNamed(cmd *cli.Command, name string) cli.Flag {
	for _, f := range cmd.Flags {
		if slices.Contains(f.Names(), name) {
			return f
		}
	}
	return nil
}

// v2's usage line: `[command options]` after a command with flags, `command [command options]`
// after the root.
const usageLine = `{{if .UsageText}}{{wrap .UsageText 3}}{{else}}{{.FullName}}{{if .VisibleFlags}} [command options]{{end}}{{if .ArgsUsage}} {{.ArgsUsage}}{{else}}{{if .Arguments}} [arguments...]{{end}}{{end}}{{end}}`

const rootHelpTemplate = `NAME:
   {{template "helpNameTemplate" .}}

USAGE:
   {{if .UsageText}}{{wrap .UsageText 3}}{{else}}{{.FullName}} {{if .VisibleFlags}}[global options]{{end}}{{if .Commands}} command [command options]{{end}}{{if .ArgsUsage}} {{.ArgsUsage}}{{else}}{{if .Arguments}} [arguments...]{{end}}{{end}}{{end}}{{if .Version}}{{if not .HideVersion}}

VERSION:
   {{.Version}}{{end}}{{end}}{{if .Description}}

DESCRIPTION:
   {{template "descriptionTemplate" .}}{{end}}
{{- if len .Authors}}

AUTHOR{{template "authorsTemplate" .}}{{end}}{{if .VisibleCommands}}

COMMANDS:{{template "visibleCommandCategoryTemplate" .}}{{end}}{{if .VisibleFlagCategories}}

GLOBAL OPTIONS:{{template "visibleFlagCategoryTemplate" .}}{{else if .VisibleFlags}}

GLOBAL OPTIONS:{{template "visibleFlagTemplate" .}}{{end}}{{if .Copyright}}

COPYRIGHT:
   {{template "copyrightTemplate" .}}{{end}}
`

const commandHelpTemplate = `NAME:
   {{template "helpNameTemplate" .}}

USAGE:
   ` + usageLine + `{{if .Category}}

CATEGORY:
   {{.Category}}{{end}}{{if .Description}}

DESCRIPTION:
   {{template "descriptionTemplate" .}}{{end}}{{if .VisibleFlagCategories}}

OPTIONS:{{template "visibleFlagCategoryTemplate" .}}{{else if .VisibleFlags}}

OPTIONS:{{template "visibleFlagTemplate" .}}{{end}}
`

const subcommandHelpTemplate = `NAME:
   {{template "helpNameTemplate" .}}

USAGE:
   ` + usageLine + `{{if .Category}}

CATEGORY:
   {{.Category}}{{end}}{{if .Description}}

DESCRIPTION:
   {{template "descriptionTemplate" .}}{{end}}{{if .Commands}}

COMMANDS:{{template "visibleCommandCategoryTemplate" .}}{{end}}{{if .VisibleFlagCategories}}

OPTIONS:{{template "visibleFlagCategoryTemplate" .}}{{else if .VisibleFlags}}

OPTIONS:{{template "visibleFlagTemplate" .}}{{end}}
`

// v2FlagString renders a flag's help line as v2 did: `value` as the placeholder when the usage
// names none (v3 prints the type), and the default shown for every flag that doesn't hide it,
// bools included.
func v2FlagString(f cli.Flag) string {
	df, ok := f.(cli.DocGenerationFlag)
	if !ok {
		return ""
	}
	placeholder, usage := unquoteUsage(df.GetUsage())
	if df.TakesValue() && placeholder == "" {
		placeholder = "value"
	}

	defaultText := ""
	if df.IsDefaultVisible() {
		defaultText = df.GetDefaultText()
		if defaultText == "" {
			defaultText = df.GetValue()
		}
	}
	if defaultText != "" {
		usage += " (default: " + defaultText + ")"
	}

	names := prefixedNames(f.Names(), placeholder)
	if mf, ok := f.(cli.DocGenerationMultiValueFlag); ok && mf.IsMultiValueFlag() {
		names += " [ " + names + " ]"
	}
	line := names + "\t" + strings.TrimSpace(usage)
	if env := df.GetEnvVars(); len(env) > 0 {
		if runtime.GOOS != "windows" || os.Getenv("PSHOME") != "" {
			line += " [$" + strings.Join(env, ", $") + "]"
		} else {
			line += " [%" + strings.Join(env, "%, %") + "%]"
		}
	}
	return line
}

// unquoteUsage returns the placeholder a usage names between backquotes, and the usage without
// the backquotes.
func unquoteUsage(usage string) (placeholder, unquoted string) {
	start := strings.IndexByte(usage, '`')
	if start < 0 {
		return "", usage
	}
	end := strings.IndexByte(usage[start+1:], '`')
	if end < 0 {
		return "", usage
	}
	name := usage[start+1 : start+1+end]
	return name, usage[:start] + name + usage[start+1+end+1:]
}

func prefixedNames(names []string, placeholder string) string {
	var b strings.Builder
	for i, name := range names {
		if name == "" {
			continue
		}
		if utf8.RuneCountInString(name) == 1 {
			b.WriteString("-")
		} else {
			b.WriteString("--")
		}
		b.WriteString(name)
		if placeholder != "" {
			b.WriteString(" " + placeholder)
		}
		if i < len(names)-1 {
			b.WriteString(", ")
		}
	}
	return b.String()
}
