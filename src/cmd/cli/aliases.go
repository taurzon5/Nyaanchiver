package main

import (
	"context"
	"strings"

	"github.com/urfave/cli/v3"
)

// An anime's aliases (decisions/173).

func handleAnimesAliasesList(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "animes aliases <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	resp, err := getClient().GetAnimeAliases(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	return printValue(resp.Aliases, "The anime has no alias")
}

func aliasArgs(c *cli.Command, usage string) (int, string, error) {
	if c.NArg() < 2 {
		return 0, "", requireArgs(c, 2, usage)
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return 0, "", err
	}
	return id, strings.Join(c.Args().Slice()[1:], " "), nil
}

func handleAnimesAliasesAdd(_ context.Context, c *cli.Command) error {
	id, name, err := aliasArgs(c, "animes aliases add <id> <name>")
	if err != nil {
		return err
	}
	if _, err := getClient().AddAnimeAlias(id, name); err != nil {
		return mapClientError(err)
	}
	return printMessage("Alias added", "Alias added")
}

func handleAnimesAliasesRemove(_ context.Context, c *cli.Command) error {
	id, name, err := aliasArgs(c, "animes aliases remove <id> <name>")
	if err != nil {
		return err
	}
	if _, err := getClient().RemoveAnimeAlias(id, name); err != nil {
		return mapClientError(err)
	}
	return printMessage("Alias removed", "Alias removed")
}
