package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"

	"github.com/urfave/cli/v3"
)

// listsCommand is `lists`: the lists made in the app, which the filters apply to (decisions/199).
// Every change reads the list (GET /lists) and saves it whole (PUT /lists/{id}).
func listsCommand() *cli.Command {
	idsUsage := "<list-id> <media-id>..."
	return &cli.Command{
		Name:  "lists",
		Usage: "List and edit the lists made in the app (what filters apply to)",
		Description: "A list holds the anime of its sources (an account's status list, an AniList custom list,\n" +
			"the anime added by hand), plus anime picked one by one, minus its exceptions. A source\n" +
			"only brings what the app fetches: a status in download_statuses, a custom list's entries\n" +
			"in those statuses or a download custom list. With no subcommand, shows every list.",
		Action: handleListsList,
		Commands: []*cli.Command{
			{Name: "list", Usage: "Show every list", Action: handleListsList},
			{Name: "show", Usage: "Show one list with the anime it holds now", ArgsUsage: "<id>", Action: handleListsShow},
			{Name: "add", Usage: "Make an empty list", ArgsUsage: "<name>", Action: handleListsAdd},
			{Name: "rename", Usage: "Rename a list (its id stays)", ArgsUsage: "<id> <name>", Action: handleListsRename},
			{Name: "delete", Usage: "Delete a list", ArgsUsage: "<id>", Flags: []cli.Flag{yesFlag()}, Action: handleListsDelete},
			{
				Name:  "source",
				Usage: "Add or remove a list's sources",
				Commands: []*cli.Command{
					{
						Name:      "add",
						Usage:     "Add a source: an account's status list, an AniList custom list or the anime added by hand",
						ArgsUsage: "<id>",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "account", Usage: `"anilist:<user>" or "mal:<user>"`},
							&cli.StringFlag{Name: "status", Usage: "A list status: " + strings.Join(files.ListStatuses, ", ")},
							&cli.StringFlag{Name: "custom-list", Usage: "An AniList custom list's name"},
							&cli.BoolFlag{Name: "added-by-hand", Usage: "The anime added by hand (no account)"},
						},
						Action: handleListsSourceAdd,
					},
					{Name: "remove", Usage: "Remove a source by its number in `lists show`", ArgsUsage: "<id> <n>", Action: handleListsSourceRemove},
				},
			},
			{
				Name:  "anime",
				Usage: "Pick anime one by one into a list, or take them out",
				Commands: []*cli.Command{
					{Name: "add", Usage: "Pick anime (AniList media ids)", ArgsUsage: idsUsage, Action: listIDsAction(func(l *files.AnimeList) *[]int { return &l.Anime }, true)},
					{Name: "remove", Usage: "Take picked anime out", ArgsUsage: idsUsage, Action: listIDsAction(func(l *files.AnimeList) *[]int { return &l.Anime }, false)},
				},
			},
			{
				Name:  "except",
				Usage: "Leave anime out of a list even when a source brings them",
				Commands: []*cli.Command{
					{Name: "add", Usage: "Add exceptions (AniList media ids)", ArgsUsage: idsUsage, Action: listIDsAction(func(l *files.AnimeList) *[]int { return &l.Except }, true)},
					{Name: "remove", Usage: "Remove exceptions", ArgsUsage: idsUsage, Action: listIDsAction(func(l *files.AnimeList) *[]int { return &l.Except }, false)},
				},
			},
		},
	}
}

func listByID(id string) (*api.AnimeList, error) {
	lists, err := getClient().GetLists()
	if err != nil {
		return nil, mapClientError(err)
	}
	for i := range lists {
		if lists[i].ID == id {
			return &lists[i], nil
		}
	}
	return nil, fmt.Errorf("no list has the id %q (see `lists`)", id)
}

func handleListsList(_ context.Context, c *cli.Command) error {
	lists, err := getClient().GetLists()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(lists, "")
	}
	if len(lists) == 0 {
		fmt.Println("No lists. Make one with `lists add <name>`.")
		return nil
	}
	for _, l := range lists {
		fmt.Printf("%s  %s  (%d source(s), %d anime now)\n", l.ID, l.Name, len(l.Sources), len(l.Members))
	}
	return nil
}

// sourceText is a source the way `lists show` numbers it.
func sourceText(s files.ListSource) string {
	switch {
	case s.AddedByHand:
		return "added by hand"
	case s.CustomList != "":
		return fmt.Sprintf("%s custom list %q", s.Account, s.CustomList)
	}
	return fmt.Sprintf("%s %s", s.Account, s.Status)
}

func handleListsShow(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "lists show <id>"); err != nil {
		return err
	}
	l, err := listByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	if outputJSON {
		return printValue(l, "")
	}
	fmt.Printf("%s (%s)\n", l.Name, l.ID)
	fmt.Println("Sources:")
	if len(l.Sources) == 0 {
		fmt.Println("  none")
	}
	for i, s := range l.Sources {
		fmt.Printf("  %d. %s\n", i+1, sourceText(s))
	}
	fmt.Printf("Picked one by one: %s\n", idsText(l.Anime))
	fmt.Printf("Exceptions: %s\n", idsText(l.Except))
	fmt.Printf("Holds now (%d): %s\n", len(l.Members), idsText(l.Members))
	return nil
}

func idsText(ids []int) string {
	if len(ids) == 0 {
		return "none"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ", ")
}

func handleListsAdd(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "lists add <name>"); err != nil {
		return err
	}
	l, err := getClient().CreateList(strings.Join(c.Args().Slice(), " "))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(l, "")
	}
	return printMessage(fmt.Sprintf("List %q made, id %s", l.Name, l.ID), "List made")
}

// saveList saves a list edited from what GET /lists returned.
func saveList(l *api.AnimeList, done string) error {
	saved, err := getClient().UpdateList(l.AnimeList)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(saved, "")
	}
	return printMessage(done, done)
}

func handleListsRename(_ context.Context, c *cli.Command) error {
	if c.NArg() < 2 {
		return fmt.Errorf("usage: lists rename <id> <name>")
	}
	l, err := listByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	l.Name = strings.Join(c.Args().Slice()[1:], " ")
	return saveList(l, "List renamed")
}

func handleListsDelete(_ context.Context, c *cli.Command) error {
	if err := requireYes(c); err != nil {
		return err
	}
	if err := requireArgs(c, 1, "lists delete <id> --yes"); err != nil {
		return err
	}
	if err := getClient().DeleteList(c.Args().Get(0)); err != nil {
		return mapClientError(err)
	}
	return printMessage("List deleted", "List deleted")
}

func handleListsSourceAdd(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "lists source add <id> (--account A --status S | --account A --custom-list X | --added-by-hand)"); err != nil {
		return err
	}
	src := files.ListSource{
		Account:     c.String("account"),
		Status:      strings.ToUpper(strings.TrimSpace(c.String("status"))),
		CustomList:  strings.TrimSpace(c.String("custom-list")),
		AddedByHand: c.Bool("added-by-hand"),
	}
	if err := src.Validate(); err != nil {
		return err
	}
	l, err := listByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	if slices.Contains(l.Sources, src) {
		return printMessage("The list already has that source", "Unchanged")
	}
	l.Sources = append(l.Sources, src)
	return saveList(l, "Source added: "+sourceText(src))
}

func handleListsSourceRemove(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "lists source remove <id> <n>"); err != nil {
		return err
	}
	l, err := listByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(c.Args().Get(1))
	if err != nil || n < 1 || n > len(l.Sources) {
		return fmt.Errorf("no source %q: `lists show %s` numbers them 1 to %d", c.Args().Get(1), l.ID, len(l.Sources))
	}
	removed := l.Sources[n-1]
	l.Sources = slices.Delete(l.Sources, n-1, n)
	return saveList(l, "Source removed: "+sourceText(removed))
}

// listIDsAction adds media ids to, or removes them from, the id list field picks.
func listIDsAction(field func(*files.AnimeList) *[]int, add bool) cli.ActionFunc {
	return func(_ context.Context, c *cli.Command) error {
		if c.NArg() < 2 {
			return fmt.Errorf("usage: <list-id> <media-id>...")
		}
		var ids []int
		for _, a := range c.Args().Slice()[1:] {
			id, err := parsePositiveInt(a, "media id")
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		l, err := listByID(c.Args().Get(0))
		if err != nil {
			return err
		}
		list := field(&l.AnimeList)
		for _, id := range ids {
			if add && !slices.Contains(*list, id) {
				*list = append(*list, id)
			}
			if !add {
				*list = slices.DeleteFunc(*list, func(x int) bool { return x == id })
			}
		}
		return saveList(l, "List updated")
	}
}
