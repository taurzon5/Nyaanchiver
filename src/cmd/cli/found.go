package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/urfave/cli/v3"
)

// Found files (decisions/215): video files already on disk, matched to the Nyaa torrent each came
// from and adopted where they are.
func foundCommand() *cli.Command {
	return &cli.Command{
		Name:  "found",
		Usage: "Match video files already on disk to their Nyaa torrents, and adopt them",
		Description: "Scan a folder of anime downloaded outside the app, even renamed, in renamed folders.\n" +
			"Each file's anime is guessed from its name and its folders' names; the anime's torrents are\n" +
			"looked for on Nyaa (the stored daily sweeps first, then searches of the search queue's budget:\n" +
			"one per Nyaa category while nothing found matches a file, and one more for an episode a file\n" +
			"added later needs), and a torrent matches a file when one of its files has exactly the file's size and\n" +
			"the same bytes. A matched torrent is adopted where the files are: its episodes are recorded\n" +
			"and qBittorrent seeds it from them. Nothing is moved. keep_found_files (on by default) keeps\n" +
			"the app from ever deleting them. With no subcommand, lists the found files.",
		Action: handleFoundList,
		Commands: []*cli.Command{
			{
				Name:   "list",
				Usage:  "List the found files and what became of each",
				Flags:  []cli.Flag{&cli.StringFlag{Name: "state", Usage: "Only this state: no_anime, waiting, unmatched, failed or adopted"}},
				Action: handleFoundList,
			},
			{
				Name:      "scan",
				Usage:     "Scan a folder for video files to match (any folder qBittorrent can see)",
				ArgsUsage: "<folder>",
				Action:    handleFoundScan,
			},
			{
				Name:      "anime",
				Usage:     "Give a found file its anime, so its torrent is looked for",
				ArgsUsage: "<id> <anime-id>",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "folder", Usage: "Give it to every file of the same folder that isn't adopted too"}},
				Action:    handleFoundAnime,
			},
			{
				Name:      "torrent",
				Usage:     "Name the Nyaa upload a found file came from (an id or a nyaa.si/view/<id> address)",
				ArgsUsage: "<id> <nyaa-id-or-url>",
				Action:    handleFoundTorrent,
			},
			{
				Name:      "retry",
				Usage:     "Look for an unmatched or failed file's torrent again",
				ArgsUsage: "<id>",
				Action:    handleFoundRetry,
			},
			{
				Name:      "forget",
				Usage:     "Take a file off the list (the file itself is never touched)",
				ArgsUsage: "<id>",
				Action:    handleFoundForget,
			},
		},
	}
}

// foundRow is a found file as the list shows it.
type foundRow struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Anime   string `json:"anime"`
	Size    string `json:"size"`
	Path    string `json:"path"`
	Torrent string `json:"torrent"`
}

func handleFoundList(_ context.Context, c *cli.Command) error {
	resp, err := getClient().GetFoundFiles()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	if resp.Scan.Running {
		fmt.Printf("Scanning %s…\n\n", resp.Scan.Folder)
	}
	var rows []foundRow
	for _, f := range resp.Files {
		if s := c.String("state"); s != "" && f.State != s {
			continue
		}
		row := foundRow{ID: f.ID, State: f.State, Anime: f.AnimeName, Size: foundSize(f.Size), Path: f.Path, Torrent: f.TorrentName}
		if f.AnimeID != 0 && row.Anime == "" {
			row.Anime = fmt.Sprintf("#%d", f.AnimeID)
		}
		if f.Reason != "" {
			row.Torrent = strings.TrimSpace(row.Torrent + " " + f.Reason)
		}
		rows = append(rows, row)
	}
	return printValue(rows, "No found files; scan a folder with `found scan <folder>`")
}

func handleFoundScan(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "found scan <folder>"); err != nil {
		return err
	}
	resp, err := getClient().ScanFoundFiles(c.Args().Get(0))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	msg := fmt.Sprintf("Scanning %s; `found list` shows the files as they are matched", resp.Folder)
	return printMessage(msg, msg)
}

func handleFoundAnime(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "found anime <id> <anime-id> [--folder]"); err != nil {
		return err
	}
	animeID, err := parsePositiveInt(c.Args().Get(1), "anime id")
	if err != nil {
		return err
	}
	f, err := getClient().SetFoundAnime(c.Args().Get(0), animeID, c.Bool("folder"))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(f, "")
	}
	msg := fmt.Sprintf("%s is %s now; its torrent will be looked for", f.Path, f.AnimeName)
	return printMessage(msg, msg)
}

func handleFoundTorrent(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "found torrent <id> <nyaa-id-or-url>"); err != nil {
		return err
	}
	f, err := getClient().SetFoundTorrent(c.Args().Get(0), c.Args().Get(1))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(f, "")
	}
	msg := fmt.Sprintf("Nyaa upload %d will be tried for %s", f.NyaaID, f.Path)
	return printMessage(msg, msg)
}

func handleFoundRetry(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "found retry <id>"); err != nil {
		return err
	}
	f, err := getClient().RetryFoundFile(c.Args().Get(0))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(f, "")
	}
	msg := fmt.Sprintf("%s waits for its torrent to be looked for again", f.Path)
	return printMessage(msg, msg)
}

func handleFoundForget(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "found forget <id>"); err != nil {
		return err
	}
	if err := mapClientError(getClient().ForgetFoundFile(c.Args().Get(0))); err != nil {
		return err
	}
	return printMessage("Taken off the list", "Taken off the list")
}

// foundSize is a file's size the way Nyaa shows one: MiB under a GiB.
func foundSize(b int64) string {
	if b < 1<<30 {
		return fmt.Sprintf("%.1f MiB", float64(b)/float64(1<<20))
	}
	return gibString(b)
}
