package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/files"

	"github.com/urfave/cli/v3"
)

// queueLimitsCommand is `queues limits`: a queue's own size ceilings and seeders floor over the
// global ones (PUT/DELETE /queues/{id}/limits, decisions/197).
func queueLimitsCommand() *cli.Command {
	return &cli.Command{
		Name:  "limits",
		Usage: "Show or set a queue's own size ceilings and seeders floor",
		Description: "A queue follows the global max_episode_torrent_size_gb, max_batch_torrent_size_gb and\n" +
			"min_seeders until it has its own; the default queue always does. `set` changes only the\n" +
			"limits named by its flags and keeps each queue's others; 0 turns a limit off for that queue.",
		Commands: []*cli.Command{
			{Name: "get", Usage: "Show a queue's limits", ArgsUsage: "<id>", Action: handleQueueLimitsGet},
			{
				Name:      "set",
				Usage:     "Give one queue or several their own limits",
				ArgsUsage: "<id>... | --all",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "all", Usage: "Set every queue but the default one"},
					&cli.FloatFlag{Name: "episode-gb", Usage: "Episode torrent ceiling in GiB (0 = off)"},
					&cli.FloatFlag{Name: "pack-gb", Usage: "Pack torrent ceiling in GiB (0 = off)"},
					&cli.IntFlag{Name: "min-seeders", Usage: "Seeders floor (0 = off)"},
				},
				Action: handleQueueLimitsSet,
			},
			{
				Name:      "global",
				Usage:     "Make queues follow every global limit again",
				ArgsUsage: "<id>... | --all",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "all", Usage: "Every queue but the default one"}},
				Action:    handleQueueLimitsGlobal,
			},
		},
	}
}

func handleQueueLimitsGet(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "queues limits get <id>"); err != nil {
		return err
	}
	q, err := queueByID(c.Args().Get(0))
	if err != nil {
		return err
	}
	cfg, err := getClient().GetConfig()
	if err != nil {
		return mapClientError(err)
	}
	limited := files.DownloadQueue{Limits: q.Limits}.Limited(cfg)
	own := func(set bool) string {
		if set {
			return "its own"
		}
		return "global"
	}
	l := q.Limits
	if l == nil {
		l = &files.QueueLimits{}
	}
	if outputJSON {
		outputJSONResponse(map[string]any{
			"limits":                      q.Limits,
			"max_episode_torrent_size_gb": limited.MaxEpisodeTorrentSizeGB,
			"max_batch_torrent_size_gb":   limited.MaxBatchTorrentSizeGB,
			"min_seeders":                 limited.MinSeeders,
		})
		return nil
	}
	fmt.Printf("%s\n", q.Name)
	fmt.Printf("  Episode ceiling: %s GiB (%s)\n", gbText(limited.MaxEpisodeTorrentSizeGB), own(l.MaxEpisodeTorrentSizeGB != nil))
	fmt.Printf("  Pack ceiling:    %s GiB (%s)\n", gbText(limited.MaxBatchTorrentSizeGB), own(l.MaxBatchTorrentSizeGB != nil))
	fmt.Printf("  Min seeders:     %d (%s)\n", limited.MinSeeders, own(l.MinSeeders != nil))
	return nil
}

func gbText(gb float64) string {
	if gb <= 0 {
		return "off, 0"
	}
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", gb), "0"), ".")
}

func handleQueueLimitsSet(_ context.Context, c *cli.Command) error {
	usage := "queues limits set <id>... | --all  [--episode-gb N] [--pack-gb N] [--min-seeders N]"
	if !c.IsSet("episode-gb") && !c.IsSet("pack-gb") && !c.IsSet("min-seeders") {
		return fmt.Errorf("name at least one limit: %s", usage)
	}
	ids, err := queueIDsFor(c, c.Args().Slice(), usage)
	if err != nil {
		return err
	}
	for _, id := range ids {
		q, err := queueByID(id)
		if err != nil {
			return err
		}
		limits := files.QueueLimits{}
		if q.Limits != nil {
			limits = *q.Limits
		}
		if c.IsSet("episode-gb") {
			v := c.Float64("episode-gb")
			limits.MaxEpisodeTorrentSizeGB = &v
		}
		if c.IsSet("pack-gb") {
			v := c.Float64("pack-gb")
			limits.MaxBatchTorrentSizeGB = &v
		}
		if c.IsSet("min-seeders") {
			v := c.Int("min-seeders")
			limits.MinSeeders = &v
		}
		if err := getClient().SetQueueLimits(id, limits); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Limits set for %s", strings.Join(ids, ", ")), "Queue limits updated")
}

func handleQueueLimitsGlobal(_ context.Context, c *cli.Command) error {
	ids, err := queueIDsFor(c, c.Args().Slice(), "queues limits global <id>... | --all")
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := getClient().ClearQueueLimits(id); err != nil {
			return fmt.Errorf("queue %s: %w", id, mapClientError(err))
		}
	}
	return printMessage(fmt.Sprintf("Following the global limits: %s", strings.Join(ids, ", ")), "Queue limits updated")
}
