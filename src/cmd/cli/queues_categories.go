package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"

	"github.com/urfave/cli/v3"
)

// queueCategoriesCommand is `queues categories`: which Nyaa categories a queue searches
// (decisions/180). A queue follows config.json's nyaa_sections until it gets its own.
func queueCategoriesCommand() *cli.Command {
	return &cli.Command{
		Name:  "categories",
		Usage: "Show or set the Nyaa categories a queue searches",
		Description: "The categories are english, non-english and raw, tried in that order: a later one is\n" +
			"searched only when the earlier ones found nothing the app could download. A queue searches\n" +
			"the global categories (`config set nyaa_sections.categories …`) until it has its own; the\n" +
			"default queue always follows the global setting.",
		Commands: []*cli.Command{
			{Name: "get", Usage: "Show the categories a queue searches", ArgsUsage: "<id>", Action: handleQueueCategoriesGet},
			{
				Name:        "set",
				Usage:       "Give one queue or several their own categories",
				ArgsUsage:   "<id>... <categories> | --all <categories>",
				Description: "<categories> is a comma-separated list of english, non-english and raw. --all sets\n" + "every queue but the default one, which follows the global setting.",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "trusted-only", Usage: "Keep only the uploaders Nyaa marked trusted"},
					&cli.BoolFlag{Name: "all", Usage: "Set every queue but the default one"},
				},
				Action: handleQueueCategoriesSet,
			},
			{
				Name:      "global",
				Usage:     "Make queues follow the global categories again",
				ArgsUsage: "<id>... | --all",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Every queue but the default one"}},
				Action:    handleQueueCategoriesGlobal,
			},
		},
	}
}

func handleQueueCategoriesGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues categories get <id>"); err != nil {
		return err
	}
	q, err := queueByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	custom := q.NyaaSections != nil
	sections := nyaa.DefaultSections()
	if custom {
		sections = *q.NyaaSections
	} else {
		cfg, err := getClient().GetConfig()
		if err != nil {
			return mapClientError(err)
		}
		sections = cfg.NyaaSections
	}
	sections = sections.Normalized()
	if outputJSON {
		outputJSONResponse(map[string]any{"custom": custom, "categories": sections.Categories, "trusted_only": sections.TrustedOnly})
		return nil
	}
	from := "global setting"
	if custom {
		from = "its own"
	}
	line := strings.Join(sections.Categories, " → ")
	if sections.TrustedOnly {
		line += " (trusted uploaders only)"
	}
	fmt.Printf("%s (%s): %s\n", q.Name, from, line)
	return nil
}

// queueIDsFor is the ids a command names, or with --all every queue but the default one. The
// default queue and, with several ids, a mistyped one are refused before any write, so a run that
// fails part way can be run again to finish it.
func queueIDsFor(c *cli.Command, ids []string, usage string) ([]string, error) {
	all := c.Bool("all")
	if (all && len(ids) != 0) || (!all && len(ids) == 0) {
		return nil, fmt.Errorf("usage: %s", usage)
	}
	if slices.Contains(ids, files.DefaultQueueID) {
		return nil, fmt.Errorf("the default queue always searches the global categories: set them with `config set nyaa_sections.categories …`")
	}
	if !all && len(ids) == 1 {
		return ids, nil
	}
	queues, err := getClient().GetQueues()
	if err != nil {
		return nil, mapClientError(err)
	}
	known := map[string]bool{}
	var every []string
	for _, q := range queues {
		known[q.ID] = true
		if q.ID != files.DefaultQueueID {
			every = append(every, q.ID)
		}
	}
	if all {
		return every, nil
	}
	for _, id := range ids {
		if !known[id] {
			return nil, fmt.Errorf("no queue has the id %q (see `queues`)", id)
		}
	}
	return ids, nil
}

func handleQueueCategoriesSet(_ context.Context, c *cli.Command) error {
	usage := "queues categories set <id>... <categories> | --all <categories>"
	args := c.Args().Slice()
	if len(args) == 0 {
		return fmt.Errorf("usage: %s", usage)
	}
	var categories []string
	for _, item := range strings.Split(args[len(args)-1], ",") {
		if item = strings.TrimSpace(item); item != "" {
			categories = append(categories, item)
		}
	}
	sections := nyaa.Sections{Categories: categories, TrustedOnly: c.Bool("trusted-only")}
	if err := sections.Validate(); err != nil || len(categories) == 0 {
		return fmt.Errorf("categories: name at least one of %s", strings.Join(nyaa.CategoryNames(), ", "))
	}
	ids, err := queueIDsFor(c, args[:len(args)-1], usage)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().SetQueueNyaaSections(id, sections); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Nyaa categories set for %s", strings.Join(ids, ", ")), "Queue categories updated")
}

func handleQueueCategoriesGlobal(_ context.Context, c *cli.Command) error {
	ids, err := queueIDsFor(c, c.Args().Slice(), "queues categories global <id>... | --all")
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().ClearQueueNyaaSections(id); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Following the global Nyaa categories: %s", strings.Join(ids, ", ")), "Queue categories updated")
}
