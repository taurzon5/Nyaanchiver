package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"

	"github.com/urfave/cli/v3"
)

// filtersCommand is `filters`: the filters on the lists made in the app (decisions/200). Every
// change reads the filter (GET /filters) and saves it whole (PUT /filters/{id}).
func filtersCommand() *cli.Command {
	return &cli.Command{
		Name:  "filters",
		Usage: "List and edit the filters (what a release must be to be taken)",
		Description: "A filter applies to the anime of its lists; a release is taken by the highest-priority\n" +
			"filter that accepts it, and an anime with filters takes nothing they all refuse. An anime\n" +
			"in no list a filter uses downloads as before. `set` merges a JSON file over the filter\n" +
			"(start from `filters show <id> --json`): every field set must pass, an empty one matches\n" +
			"anything. With no subcommand, shows every filter.",
		Action: handleFiltersList,
		Commands: []*cli.Command{
			{Name: "list", Usage: "Show every filter", Action: handleFiltersList},
			{Name: "show", Usage: "Show one filter (--json for the file `set` takes)", ArgsUsage: "<id>", Action: handleFiltersShow},
			{Name: "add", Usage: "Make a filter (enabled, priority 0, on no list)", ArgsUsage: "<name>", Action: handleFiltersAdd},
			{Name: "rename", Usage: "Rename a filter (its id stays)", ArgsUsage: "<id> <name>", Action: filterEdit(2, "filters rename <id> <name>", func(f *files.Filter, args []string) error {
				f.Name = strings.Join(args, " ")
				return nil
			})},
			{Name: "delete", Usage: "Delete a filter", ArgsUsage: "<id>", Flags: []cli.Flag{yesFlag()}, Action: handleFiltersDelete},
			{Name: "enable", Usage: "Turn a filter on", ArgsUsage: "<id>", Action: filterEdit(1, "filters enable <id>", func(f *files.Filter, _ []string) error { f.Enabled = true; return nil })},
			{Name: "disable", Usage: "Turn a filter off", ArgsUsage: "<id>", Action: filterEdit(1, "filters disable <id>", func(f *files.Filter, _ []string) error { f.Enabled = false; return nil })},
			{Name: "priority", Usage: "Set a filter's priority (higher wins)", ArgsUsage: "<id> <n>", Action: filterEdit(2, "filters priority <id> <n>", func(f *files.Filter, args []string) error {
				n, err := strconv.Atoi(args[0])
				if err != nil {
					return fmt.Errorf("priority must be a whole number, got %q", args[0])
				}
				f.Priority = n
				return nil
			})},
			{Name: "lists", Usage: "Set the lists a filter applies to (none: it applies to nothing)", ArgsUsage: "<id> [<list-id>...]", Action: filterEdit(1, "filters lists <id> <list-id>...", func(f *files.Filter, args []string) error {
				f.Lists = args
				return nil
			})},
			{Name: "set", Usage: "Merge a JSON file (- for stdin) over a filter", ArgsUsage: "<id> <file|->", Action: handleFiltersSet},
			{Name: "for", Usage: "Show the lists that hold an anime and the filters that apply to it", ArgsUsage: "<anime-id>", Action: handleFiltersFor},
		},
	}
}

func filterByID(id string) (*files.Filter, error) {
	filters, err := getClient().GetFilters()
	if err != nil {
		return nil, mapClientError(err)
	}
	for i := range filters {
		if filters[i].ID == id {
			return &filters[i], nil
		}
	}
	return nil, fmt.Errorf("no filter has the id %q (see `filters`)", id)
}

func handleFiltersList(_ context.Context, c *cli.Command) error {
	filters, err := getClient().GetFilters()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(filters, "")
	}
	if len(filters) == 0 {
		fmt.Println("No filters. Make one with `filters add <name>`.")
		return nil
	}
	for _, f := range filters {
		state := "on"
		if !f.Enabled {
			state = "off"
		}
		lists := "no list"
		if len(f.Lists) > 0 {
			lists = "lists " + strings.Join(f.Lists, ", ")
		}
		fmt.Printf("%s  %s  (priority %d, %s, %s)\n", f.ID, f.Name, f.Priority, state, lists)
	}
	return nil
}

func handleFiltersShow(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "filters show <id>"); err != nil {
		return err
	}
	f, err := filterByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	if outputJSON {
		return printValue(f, "")
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func handleFiltersAdd(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "filters add <name>"); err != nil {
		return err
	}
	f, err := getClient().CreateFilter(strings.Join(c.Args().Slice(), " "))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(f, "")
	}
	return printMessage(fmt.Sprintf("Filter %q made, id %s: give it lists with `filters lists %s <list-id>`", f.Name, f.ID, f.ID), "Filter made")
}

func saveFilter(f *files.Filter, done string) error {
	saved, err := getClient().UpdateFilter(*f)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(saved, "")
	}
	return printMessage(done, done)
}

// filterEdit reads a filter, changes it with the arguments after the id, and saves it whole.
func filterEdit(minArgs int, usage string, change func(*files.Filter, []string) error) cli.ActionFunc {
	return func(_ context.Context, c *cli.Command) error {
		if c.NArg() < minArgs {
			return fmt.Errorf("usage: %s", usage)
		}
		f, err := filterByID(c.Args().Get(0))
		if err != nil {
			return err
		}
		if err := change(f, c.Args().Slice()[1:]); err != nil {
			return err
		}
		return saveFilter(f, "Filter updated")
	}
}

func handleFiltersDelete(_ context.Context, c *cli.Command) error {
	if err := requireYes(c); err != nil {
		return err
	}
	if err := requireArgs(c, 1, "filters delete <id> --yes"); err != nil {
		return err
	}
	if err := getClient().DeleteFilter(c.Args().Get(0)); err != nil {
		return mapClientError(err)
	}
	return printMessage("Filter deleted", "Filter deleted")
}

// handleFiltersSet merges the file over the saved filter: a field the file names replaces the
// filter's, the others stay; the id stays whatever the file says.
func handleFiltersSet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "filters set <id> <file|->"); err != nil {
		return err
	}
	f, err := filterByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	id := f.ID
	if err := readJSONArg(c.Args().Get(1), f); err != nil {
		return err
	}
	f.ID = id
	return saveFilter(f, "Filter updated")
}

func handleFiltersFor(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "filters for <anime-id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "anime id")
	if err != nil {
		return err
	}
	resp, err := getClient().GetAnimeFilters(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	fmt.Printf("Lists: %s\n", strings.Join(append([]string{}, resp.Lists...), ", "))
	if len(resp.Lists) == 0 {
		fmt.Println("  (in no list: it downloads with no filter)")
	}
	if len(resp.Filters) == 0 {
		fmt.Println("Filters: none (it downloads with no filter)")
		return nil
	}
	fmt.Println("Filters, best first:")
	for _, f := range resp.Filters {
		fmt.Printf("  %s  %s  (priority %d)\n", f.ID, f.Name, f.Priority)
	}
	return nil
}
