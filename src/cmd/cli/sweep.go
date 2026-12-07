package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"

	"github.com/urfave/cli/v3"
)

// sweepCommand is `sweep`: the daily sweep's state, and `sweep run` (decisions/190).
func sweepCommand() *cli.Command {
	return &cli.Command{
		Name:  "sweep",
		Usage: "Show the daily sweep of Nyaa's uploads, or run one now",
		Description: "Once a day, at sweep_hour (local time), the app reads every upload Nyaa listed since the\n" +
			"last sweep in the first Nyaa category of each categories setting, and keeps them\n" +
			"sweep_keep_days on disk.\n" +
			"Every check matches the anime against the last day's sweeps without going online; what\n" +
			"they leave missing waits in the search queue (`search-queue`). After downtime a sweep\n" +
			"reads back to the last upload it read, at most sweep_catch_up_days. With no\n" +
			"subcommand, shows the last sweep and the next one.",
		Action: handleSweepStatus,
		Commands: []*cli.Command{
			{Name: "status", Usage: "Show the last sweep and the next one", Action: handleSweepStatus},
			{Name: "run", Usage: "Sweep now, then check", Action: handleSweepRun},
		},
	}
}

func handleSweepStatus(_ context.Context, c *cli.Command) error {
	st, err := getClient().GetSweep()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	if st.Last == nil {
		fmt.Println("Last sweep: none yet")
	} else {
		line := fmt.Sprintf("Last sweep: %s, %d uploads in %d requests", st.Last.ReadAt.Local().Format("2006-01-02 15:04"), st.Last.Rows, st.Last.Requests)
		if st.Last.Oldest != nil {
			line += fmt.Sprintf(", back to %s", st.Last.Oldest.Local().Format("2006-01-02 15:04"))
		}
		fmt.Println(line)
		for cat, msg := range st.Last.Errors {
			fmt.Printf("  %s could not be read: %s\n", cat, msg)
		}
	}
	switch {
	case st.Running:
		fmt.Println("Next sweep: running now")
	case st.NextAt != nil:
		fmt.Printf("Next sweep: %s\n", st.NextAt.Local().Format("2006-01-02 15:04"))
	default:
		fmt.Println("Next sweep: the loop is stopped")
	}
	fmt.Printf("Categories: %s\n", strings.Join(st.Categories, ", "))
	if st.LastError != "" {
		fmt.Printf("Last attempt failed: %s\n", st.LastError)
	}
	return nil
}

func handleSweepRun(_ context.Context, c *cli.Command) error {
	if err := getClient().RunSweep(); err != nil {
		return mapClientError(err)
	}
	return printMessage("Sweep started; a check follows it (`sweep` shows when it is done)", "Sweep started")
}

// searchQueueCommand is `search-queue`: the search queue's budget and the titles waiting
// (decisions/191).
func searchQueueCommand() *cli.Command {
	return &cli.Command{
		Name:  "search-queue",
		Usage: "Show the search queue: its budget, the next search and the titles waiting",
		Description: "The search queue is where the online Nyaa searches wait: an anime the sweeps left an\n" +
			"episode missing for (search_queue_after_hours after it aired), an anime just added, a\n" +
			"finished anime's openings and endings, a followed book title's volumes. It\n" +
			"runs search_queue_budget searches per search_queue_period, spread evenly over the\n" +
			"search_queue_windows, one anime at a time; a release it finds downloads at once. An anime\n" +
			"whose search leaves an episode missing waits 1 h, then 2 h, 4 h ... up to 24 h before its\n" +
			"next. Not the download queues (`queues`), which order and rank the searches.",
		Action: handleSearchQueue,
	}
}

func handleSearchQueue(_ context.Context, c *cli.Command) error {
	st, err := getClient().GetSearchQueue()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	fmt.Printf("Budget: %d of %d left this %s (one search every %s)\n", st.BudgetLeft, st.Budget, st.Period, (time.Duration(st.Spacing) * time.Second).Round(time.Second))
	switch {
	case st.Running:
		fmt.Println("Next search: running now")
	case st.NextSearchAt != nil:
		fmt.Printf("Next search: %s\n", st.NextSearchAt.Local().Format("2006-01-02 15:04"))
	case len(st.Entries) == 0:
		fmt.Println("Next search: nothing waiting")
	default:
		fmt.Println("Next search: the loop is stopped")
	}
	if !st.Open {
		fmt.Println("Outside the search windows now")
	}
	type row struct {
		ID       int    `json:"id"`
		Title    string `json:"title"`
		Reason   string `json:"reason"`
		Episodes string `json:"episodes"`
		Joined   string `json:"joined"`
		Retry    string `json:"retry"`
	}
	rows := make([]row, 0, len(st.Entries))
	for _, e := range st.Entries {
		retry := ""
		if e.RetryAt.After(time.Now()) {
			retry = e.RetryAt.Local().Format("01-02 15:04")
		}
		rows = append(rows, row{ID: e.MediaID, Title: e.Name, Reason: searchReasonLabel(e.Reason), Episodes: episodeRanges(e.Episodes), Joined: e.JoinedAt.Local().Format("01-02 15:04"), Retry: retry})
	}
	return writeSliceTable(rows, "Nothing waiting for a search")
}

// searchReasonLabel says what a search-queue entry searches for. A book entry's id is an AniList
// MANGA id, not an anime's (decisions/232).
func searchReasonLabel(reason string) string {
	switch reason {
	case files.SearchReasonNew:
		return "new anime"
	case files.SearchReasonOPED:
		return "openings and endings"
	case files.SearchReasonBook:
		return "book title"
	}
	return "missing episode"
}

// episodeRanges writes 1,2,3,5 as "1-3, 5".
func episodeRanges(eps []int) string {
	var parts []string
	for i := 0; i < len(eps); {
		j := i
		for j+1 < len(eps) && eps[j+1] == eps[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", eps[i], eps[j]))
		} else {
			parts = append(parts, fmt.Sprint(eps[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// queueRightAwayCommand is `queues right-away`: whether a queue takes airing episodes from Nyaa's
// RSS feed at once (decisions/193).
func queueRightAwayCommand() *cli.Command {
	return &cli.Command{
		Name:  "right-away",
		Usage: "Show or set whether a queue downloads airing episodes right away",
		Description: "Right away, a check reads Nyaa's RSS feed and takes a matching airing episode at once\n" +
			"instead of waiting for the daily sweep. A queue follows the global setting\n" +
			"(`config set right_away_airing true`) until it has its own; the default queue always does.",
		Commands: []*cli.Command{
			{Name: "get", Usage: "Show a queue's setting", ArgsUsage: "<id>", Action: handleQueueRightAwayGet},
			{
				Name:      "set",
				Usage:     "Give one queue or several their own setting",
				ArgsUsage: "<id>... on|off | --all on|off",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Set every queue but the default one"}},
				Action:    handleQueueRightAwaySet,
			},
			{
				Name:      "global",
				Usage:     "Make queues follow the global setting again",
				ArgsUsage: "<id>... | --all",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Every queue but the default one"}},
				Action:    handleQueueRightAwayGlobal,
			},
		},
	}
}

func handleQueueRightAwayGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues right-away get <id>"); err != nil {
		return err
	}
	q, err := queueByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	custom := q.RightAway != nil
	on := false
	if custom {
		on = *q.RightAway
	} else {
		cfg, err := getClient().GetConfig()
		if err != nil {
			return mapClientError(err)
		}
		on = cfg.RightAwayAiring
	}
	if outputJSON {
		outputJSONResponse(map[string]any{"custom": custom, "on": on})
		return nil
	}
	from := "global setting"
	if custom {
		from = "its own"
	}
	state := "off (airing episodes wait for the sweep)"
	if on {
		state = "on (airing episodes come from the RSS feed at once)"
	}
	fmt.Printf("%s (%s): %s\n", q.Name, from, state)
	return nil
}

func handleQueueRightAwaySet(_ context.Context, c *cli.Command) error {
	usage := "queues right-away set <id>... on|off | --all on|off"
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
		if err := getClient().SetQueueRightAway(id, on); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Right-away download set for %s", strings.Join(ids, ", ")), "Queue right-away updated")
}

func handleQueueRightAwayGlobal(_ context.Context, c *cli.Command) error {
	ids, err := queueIDsFor(c, c.Args().Slice(), "queues right-away global <id>... | --all")
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().ClearQueueRightAway(id); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Following the global right-away setting: %s", strings.Join(ids, ", ")), "Queue right-away updated")
}
