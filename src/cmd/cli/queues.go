package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"

	"github.com/urfave/cli/v3"
)

func queuesCommand() *cli.Command {
	return &cli.Command{
		Name:  "queues",
		Usage: "List and manage the download queues",
		Description: "Queues search in their order: a later queue's searches wait for the earlier queues'.\n" +
			"Downloads share max_concurrent_downloads, whatever their queue. Each queue ranks releases\n" +
			"with its own priorities (the ignore list is shared). Every anime is in one queue: the\n" +
			"default one until it is moved (`animes queue`, or `animes add --queue`). The default\n" +
			"queue can't be deleted; its priorities are the ones `priorities get` shows. A queue\n" +
			"searches the global Nyaa categories until `queues categories set` gives it its own. With\n" +
			"no subcommand, lists the queues.",
		Action: handleQueuesList,
		Commands: []*cli.Command{
			{Name: "list", Usage: "List the queues in their order", Action: handleQueuesList},
			{
				Name:      "add",
				Usage:     "Make a queue at the end of the order, ranking as a copy of the default queue",
				ArgsUsage: "<name>",
				Action:    handleQueuesAdd,
			},
			{Name: "rename", Usage: "Rename a queue (its id stays)", ArgsUsage: "<id> <name>", Action: handleQueuesRename},
			{
				Name:        "order",
				Usage:       "Set the queues' order",
				ArgsUsage:   "<id> <id>...",
				Description: "Name every queue's id once, the first to search first. `queues` shows the ids.",
				Action:      handleQueuesOrder,
			},
			{
				Name:      "delete",
				Usage:     "Delete a queue; its anime go back to the default queue",
				ArgsUsage: "<id>",
				Flags:     []cli.Flag{yesFlag()},
				Action:    handleQueuesDelete,
			},
			{
				Name:  "priorities",
				Usage: "Show or set a queue's ranking",
				Commands: []*cli.Command{
					{Name: "get", Usage: "Show a queue's ranking", ArgsUsage: "<id>", Action: handleQueuePrioritiesGet},
					{
						Name:      "set",
						Usage:     "Set the ranking of one queue or several together from a JSON file (- for stdin)",
						ArgsUsage: "<id>... <file|-> | --all <file|->",
						Description: "The lists the JSON names replace each queue's; the others keep each queue's own\n" +
							"value, as when the Priorities page edits the queues ticked together. Start from\n" +
							"`queues priorities get <id> --json`. For the default queue this writes the\n" +
							"config's priorities, as `priorities set` does. The ignore list is the default\n" +
							"queue's alone (every queue shares it): only `set default <file>` sends it, and\n" +
							"with several ids or --all the file's is sent to no queue. A null list is skipped\n" +
							"(send [] to empty one).",
						Flags:  []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Set every queue"}},
						Action: handleQueuePrioritiesSet,
					},
				},
			},
			queueCategoriesCommand(),
			queueRightAwayCommand(),
			queueLimitsCommand(),
			queueOPEDCommand(),
		},
	}
}

func handleQueuesList(_ context.Context, c *cli.Command) error {
	queues, err := getClient().GetQueues()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(queues)
		return nil
	}
	type row struct {
		Order  int    `json:"order"`
		ID     string `json:"id"`
		Name   string `json:"name"`
		Animes string `json:"animes"`
	}
	rows := make([]row, 0, len(queues))
	for i, q := range queues {
		animes := fmt.Sprint(len(q.Animes))
		if q.Default {
			animes = "every other anime"
		}
		rows = append(rows, row{Order: i + 1, ID: q.ID, Name: q.Name, Animes: animes})
	}
	return writeSliceTable(rows, "No queues")
}

func handleQueuesAdd(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues add <name>"); err != nil {
		return err
	}
	q, err := getClient().CreateQueue(c.Args().Get(0))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(q)
		return nil
	}
	fmt.Printf("Queue %q made with id %s\n", q.Name, q.ID)
	return nil
}

func handleQueuesRename(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "queues rename <id> <name>"); err != nil {
		return err
	}
	if err := mapClientError(getClient().RenameQueue(c.Args().Get(0), c.Args().Get(1))); err != nil {
		return err
	}
	return printMessage("Queue renamed", "Queue renamed")
}

func handleQueuesOrder(_ context.Context, c *cli.Command) error {
	if c.NArg() < 1 {
		return fmt.Errorf("usage: queues order <id> <id>...")
	}
	if err := mapClientError(getClient().OrderQueues(c.Args().Slice())); err != nil {
		return err
	}
	return printMessage("Queue order: "+strings.Join(c.Args().Slice(), ", "), "Queue order saved")
}

func handleQueuesDelete(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues delete <id>"); err != nil {
		return err
	}
	if err := requireYes(c); err != nil {
		return err
	}
	moved, err := getClient().DeleteQueue(c.Args().Get(0))
	if err != nil {
		return mapClientError(err)
	}
	return printMessage(fmt.Sprintf("Queue deleted; %d anime went back to the default queue", moved), "Queue deleted")
}

func queueByID(id string) (*api.Queue, error) {
	queues, err := getClient().GetQueues()
	if err != nil {
		return nil, mapClientError(err)
	}
	for _, q := range queues {
		if q.ID == id {
			return &q, nil
		}
	}
	return nil, fmt.Errorf("no queue has the id %q (see `queues`)", id)
}

func handleQueuePrioritiesGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues priorities get <id>"); err != nil {
		return err
	}
	q, err := queueByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	return printValue(q.Priorities, "")
}

// handleQueuePrioritiesSet sends the lists the JSON names to each queue given, through the partial
// PUT /queues/{id}/priorities: what it names replaces the queue's, the rest stays each queue's own.
// Several queues are checked against `queues` first, so a mistyped id changes none of them. The
// ignore list is the default queue's alone (decisions/164): it goes only with `set default`, since
// a file for several queues is usually another queue's dump, whose copy nothing reads. A null list
// is skipped, a family's included (dropNullLists): a dump can carry one, and it would clear the
// list in every queue named.
func handleQueuePrioritiesSet(_ context.Context, c *cli.Command) error {
	usage := "queues priorities set <id>... <file|-> | --all <file|->"
	all := c.Bool("all")
	if (all && c.NArg() != 1) || (!all && c.NArg() < 2) {
		return fmt.Errorf("usage: %s", usage)
	}
	args := c.Args().Slice()
	var lists map[string]json.RawMessage
	if err := readJSONArg(args[len(args)-1], &lists); err != nil {
		return err
	}
	if err := dropNullLists(lists); err != nil {
		return err
	}
	ids := args[:len(args)-1]
	several := all || len(ids) > 1
	if several {
		queues, err := getClient().GetQueues()
		if err != nil {
			return mapClientError(err)
		}
		known := map[string]bool{}
		var every []string
		for _, q := range queues {
			known[q.ID] = true
			every = append(every, q.ID)
		}
		if all {
			ids = every
		}
		for _, id := range ids {
			if !known[id] {
				return fmt.Errorf("no queue has the id %q (see `queues`)", id)
			}
		}
	}
	_, hasIgnore := lists["ignore_list"]
	for _, id := range ids {
		body := lists
		if several || id != files.DefaultQueueID {
			body = maps.Clone(lists)
			delete(body, "ignore_list")
		}
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := getClient().UpdateQueuePriorities(id, data); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	if several && hasIgnore && !outputJSON {
		fmt.Println("The file's ignore_list was sent to no queue: it is the default queue's alone; set it with `queues priorities set default <file>`")
	}
	if len(ids) == 1 {
		return printMessage("Queue ranking updated", "Queue ranking updated")
	}
	return printMessage(fmt.Sprintf("Ranking updated for %d queues: %s", len(ids), strings.Join(ids, ", ")), "Queue rankings updated")
}

// dropNullLists removes the null lists of a ranking file: the top-level ones and those inside a
// family's ranking ("bd": {"fansubs": null}), which the server would otherwise decode as empty
// (decisions/195).
func dropNullLists(lists map[string]json.RawMessage) error {
	for key, value := range lists {
		if string(value) == "null" {
			delete(lists, key)
			continue
		}
		if !slices.Contains(nyaa.Families, key) {
			continue
		}
		var family map[string]json.RawMessage
		if err := json.Unmarshal(value, &family); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		for k, v := range family {
			if string(v) == "null" {
				delete(family, k)
			}
		}
		data, err := json.Marshal(family)
		if err != nil {
			return err
		}
		lists[key] = data
	}
	return nil
}
