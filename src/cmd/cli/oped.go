package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
)

// animesOPEDCommand is `animes op-ed`: an anime's creditless openings and endings (decisions/211).
func animesOPEDCommand() *cli.Command {
	return &cli.Command{
		Name:  "op-ed",
		Usage: "Show or get an anime's creditless openings and endings (NCOP/NCED)",
		Description: "The app can take a finished anime's creditless openings and endings on their own, from\n" +
			"whatever Nyaa torrent carries them, downloading only those files of it into the series'\n" +
			"Extras folder. With the setting on (`config set download_op_ed true`, a queue's own with\n" +
			"`queues op-ed`, the anime's own with `animes settings <id> op-ed on|off|default`), the\n" +
			"search queue looks for them once the anime finished airing and its episodes are downloaded,\n" +
			"and again every week while it finds none.",
		Commands: []*cli.Command{
			{
				Name:      "status",
				Usage:     "Show the setting the anime follows, what was taken and the queued search",
				ArgsUsage: "<id>",
				Action:    handleAnimesOPEDStatus,
			},
			{
				Name:      "get",
				Usage:     "Search Nyaa now and download the anime's creditless openings and endings",
				ArgsUsage: "<id>",
				Description: "Works whatever the setting says, and spends no search queue budget. Refused when they\n" +
					"were taken already and their torrent is still there, or a downloaded pack of the anime\n" +
					"holds some.",
				Action: handleAnimesOPEDGet,
			},
		},
	}
}

func handleAnimesOPEDStatus(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "animes op-ed status <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	st, err := getClient().AnimeOPED(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	state := "off"
	if st.Enabled {
		state = "on"
	}
	from := map[string]string{daemon.OPEDFromAnime: "the anime's own", daemon.OPEDFromQueue: "its queue's", daemon.OPEDFromGlobal: "global setting"}[st.Source]
	fmt.Printf("Setting: %s (%s)\n", state, from)
	switch {
	case st.Record != nil:
		where := "its torrent is gone"
		if st.InLibrary {
			where = "in the library"
		}
		fmt.Printf("Taken: %s (%d files, %s)\n", st.Record.Release, len(st.Record.Files), where)
		for _, f := range st.Record.Files {
			fmt.Printf("  %s\n", f)
		}
	case st.InPack:
		fmt.Println("A downloaded pack of the anime already holds creditless openings or endings")
	}
	if st.Queued {
		next := "when its turn comes"
		if st.NextSearchAt != nil {
			next = st.NextSearchAt.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("Queued: next search %s\n", next)
	}
	return nil
}

func handleAnimesOPEDGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "animes op-ed get <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	result, err := getClient().GetOPEDNow(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(result)
		return nil
	}
	if !result.Found {
		fmt.Printf("No release with the anime's creditless openings or endings (%d matched, %d file lists read)\n", result.Candidates, result.Checked)
		return nil
	}
	fmt.Printf("Downloading %d files of %s into Extras:\n", len(result.Files), result.Release)
	for _, f := range result.Files {
		fmt.Printf("  %s\n", f)
	}
	return nil
}

// queueOPEDCommand is `queues op-ed`: whether a queue's finished anime get their creditless
// openings and endings (decisions/211).
func queueOPEDCommand() *cli.Command {
	return &cli.Command{
		Name:  "op-ed",
		Usage: "Show or set whether a queue takes its anime's creditless openings and endings",
		Description: "A queue follows the global setting (`config set download_op_ed true`) until it has its own;\n" +
			"the default queue always does. An anime's own setting (`animes settings <id> op-ed ...`)\n" +
			"wins over its queue's.",
		Commands: []*cli.Command{
			{Name: "get", Usage: "Show a queue's setting", ArgsUsage: "<id>", Action: handleQueueOPEDGet},
			{
				Name:      "set",
				Usage:     "Give one queue or several their own setting",
				ArgsUsage: "<id>... on|off | --all on|off",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Set every queue but the default one"}},
				Action:    handleQueueOPEDSet,
			},
			{
				Name:      "global",
				Usage:     "Make queues follow the global setting again",
				ArgsUsage: "<id>... | --all",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Every queue but the default one"}},
				Action:    handleQueueOPEDGlobal,
			},
		},
	}
}

func handleQueueOPEDGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues op-ed get <id>"); err != nil {
		return err
	}
	q, err := queueByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	custom := q.OPED != nil
	on := false
	if custom {
		on = *q.OPED
	} else {
		cfg, err := getClient().GetConfig()
		if err != nil {
			return mapClientError(err)
		}
		on = cfg.DownloadOPED
	}
	if outputJSON {
		outputJSONResponse(map[string]any{"custom": custom, "on": on})
		return nil
	}
	from := "global setting"
	if custom {
		from = "its own"
	}
	state := "off"
	if on {
		state = "on (finished anime get their creditless openings and endings)"
	}
	fmt.Printf("%s (%s): %s\n", q.Name, from, state)
	return nil
}

func handleQueueOPEDSet(_ context.Context, c *cli.Command) error {
	usage := "queues op-ed set <id>... on|off | --all on|off"
	args := c.Args().Slice()
	if len(args) == 0 {
		return fmt.Errorf("usage: %s", usage)
	}
	var on bool
	switch args[len(args)-1] {
	case "on":
		on = true
	case "off":
	default:
		return fmt.Errorf("usage: %s", usage)
	}
	ids, err := queueIDsFor(c, args[:len(args)-1], usage)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().SetQueueOPED(id, on); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("OP/ED download set for %s", strings.Join(ids, ", ")), "Queue OP/ED updated")
}

func handleQueueOPEDGlobal(_ context.Context, c *cli.Command) error {
	ids, err := queueIDsFor(c, c.Args().Slice(), "queues op-ed global <id>... | --all")
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().ClearQueueOPED(id); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Following the global OP/ED setting: %s", strings.Join(ids, ", ")), "Queue OP/ED updated")
}
