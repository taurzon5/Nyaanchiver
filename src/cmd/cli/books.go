package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/urfave/cli/v3"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
	"github.com/taurzon5/Nyaanchiver/src/internal/files"
	"github.com/taurzon5/Nyaanchiver/src/internal/nyaa"
)

// booksCommand is `books`: the manga and light novels the app follows (the books spec, build
// step 3; decisions/229).
func booksCommand() *cli.Command {
	return &cli.Command{
		Name:  "books",
		Usage: "List and manage the manga and light novels the app follows",
		Description: "Book titles are AniList manga, one-shots and light novels, followed apart from anime.\n" +
			"Books are off until `config set books_enabled true`; titles can be added by hand either way,\n" +
			"and while off nothing downloads on its own (`books download` and `books get-now` still do).\n" +
			"Their volumes go to the download folders of kind books (`config set download_roots …`).",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "account", Usage: "Only titles on this account's reading list: `USER` or SOURCE:USER (anilist:alice, mal:alice); repeat for several"},
			&cli.StringFlag{Name: "kind", Usage: "Only this kind: manga or light-novel"},
		},
		Action: handleBooks,
		Commands: []*cli.Command{
			{
				Name:      "search",
				Usage:     "Search the manga, one-shots and light novels of AniList and Kitsu",
				ArgsUsage: "<term>",
				Action:    handleBooksSearch,
			},
			{
				Name:      "add",
				Usage:     "Follow a title by hand: by the id `books search` shows, or any series by its name",
				ArgsUsage: "<id> | --name TITLE",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "name", Usage: "Follow the series of this `TITLE`, for one neither site lists"},
					&cli.StringFlag{Name: "kind", Usage: "With --name: manga or light-novel", Value: "manga"},
				},
				Action: handleBooksAdd,
			},
			{
				Name:      "show",
				Usage:     "Show a followed title",
				ArgsUsage: "<id>",
				Action:    handleBooksShow,
			},
			{
				Name:      "remove",
				Usage:     "Stop following a title added by hand (its downloaded volumes stay)",
				ArgsUsage: "<id>",
				Flags:     []cli.Flag{yesFlag()},
				Action:    handleBooksRemove,
			},
			{
				Name:      "candidates",
				Usage:     "List a title's releases on Nyaa's Literature (English-translated), biggest first",
				ArgsUsage: "<id>",
				Flags:     []cli.Flag{&cli.StringFlag{Name: "query", Aliases: []string{"q"}, Usage: "Search `TEXT` instead of the title's names"}},
				Action:    handleBooksCandidates,
			},
			{
				Name:      "candidate",
				Usage:     "Show a release's files: kind, format, volumes, and what a download takes",
				ArgsUsage: "<id> <nyaa-id>",
				Action:    handleBooksCandidate,
			},
			{
				Name:      "download",
				Usage:     "Download a release of a title into its books folder (follows the title by hand if needed)",
				ArgsUsage: "<id> <nyaa-id>",
				Description: "The release comes from `books candidates` (listed in the last 10 minutes), or from --magnet.\n" +
					"It takes the files `books candidate` shows ticked: one format per volume, the preferred one.\n" +
					"--skip-file leaves a file out; giving any replaces the default choice.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "magnet", Usage: "The release's magnet, when it wasn't listed by `books candidates`"},
					&cli.StringFlag{Name: "name", Usage: "The release's name, with --magnet"},
					&cli.StringSliceFlag{Name: "skip-file", Usage: "A file of the torrent not to download, as `books candidate` names it; repeat for several"},
				},
				Action: handleBooksDownload,
			},
			{
				Name:      "get-now",
				Usage:     "Search a title now and download its missing volumes by the fixed rule (outside the search queue)",
				ArgsUsage: "<id>",
				Action:    handleBooksGetNow,
			},
			{
				Name:  "daily",
				Usage: "Show what the daily scan made of the last sweep's Literature uploads",
				Description: "The daily scan (`config set book_daily_scan true`, off by default) judges each daily sweep's new\n" +
					"English Literature uploads and downloads those that pass its filters (book_scan_*), whatever\n" +
					"title they are, each into a folder named after its title. It follows nothing, and leaves a\n" +
					"followed title's releases to the title's own downloads. AniList is asked only with book_scan_anilist on (off by default).",
				Action: handleBooksDaily,
			},
			{
				Name:  "past-scan",
				Usage: "Show the past scan: older English Literature uploads still seeded, judged like the daily scan",
				Description: "The past scan reads Nyaa's English Literature sorted by seeders, most first, 75 releases a page\n" +
					"(Nyaa lists 100 pages at most), and downloads what passes the daily scan's filters (book_scan_*),\n" +
					"each into a folder named after its title. It stops at a release with fewer seeders than asked, at the\n" +
					"pages asked, once its size budget is spent, or when stopped. Started by hand; it doesn't need\n" +
					"book_daily_scan. What it judged is kept until the daemon restarts.",
				Action: handleBooksPastScan,
				Commands: []*cli.Command{
					{
						Name:  "start",
						Usage: "Start a past scan in the background",
						Flags: []cli.Flag{
							&cli.StringFlag{Name: "query", Aliases: []string{"q"}, Usage: "Only Nyaa's search for `WORDS` instead of the whole category"},
							&cli.IntFlag{Name: "pages", Usage: "Listing pages to read, 75 releases each, 1 to 100 (default 10)"},
							&cli.IntFlag{Name: "min-seeders", Usage: "Stop at the first release with fewer seeders (default min_seeders, at least 1)"},
							&cli.FloatFlag{Name: "max-gb", Usage: "What it may download in all, in GiB (default 50)"},
						},
						Action: handleBooksPastScanStart,
					},
					{
						Name:   "stop",
						Usage:  "Stop the running past scan after the release it is on",
						Action: handleBooksPastScanStop,
					},
				},
			},
			{
				Name:  "settings",
				Usage: "Change a title's own settings",
				Commands: []*cli.Command{
					{
						Name:      "auto-download",
						Usage:     "Whether its volumes download on their own: on, off, or default (on)",
						ArgsUsage: "<id> on|off|default",
						Action:    handleBooksSettingsAutoDownload,
					},
					{
						Name:      "root",
						Usage:     "The books download folder it goes to, by name, or none for the fill order",
						ArgsUsage: "<id> <name>|none",
						Action:    handleBooksSettingsRoot,
					},
				},
			},
		},
	}
}

func handleBooks(_ context.Context, c *cli.Command) error {
	kind := ""
	switch c.String("kind") {
	case "":
	case "manga":
		kind = anilist.BookKindManga
	case "light-novel", "light_novel", "ln":
		kind = anilist.BookKindLightNovel
	default:
		return &cliError{exitCode: 2, code: "INVALID_ARGUMENT", message: "--kind must be manga or light-novel"}
	}
	st, err := getClient().Books()
	if err != nil {
		return mapClientError(err)
	}
	var titles []daemon.BookView
	for _, b := range st.Titles {
		if (kind == "" || b.Kind == kind) && onAccounts(b, c.StringSlice("account")) {
			titles = append(titles, b)
		}
	}
	if outputJSON {
		st.Titles = titles
		outputJSONResponse(st)
		return nil
	}
	if !st.Enabled {
		fmt.Println("Books are off: `config set books_enabled true` turns them on.")
	}
	if st.CheckError != "" {
		fmt.Printf("The last book check couldn't read a reading list: %s\n", st.CheckError)
	}
	if st.MediaError != "" {
		fmt.Printf("AniList couldn't be read (%s): saved names shown.\n", st.MediaError)
	}
	if len(titles) == 0 {
		fmt.Println("No book titles followed. Add one with `books search <term>` and `books add <id>`, or turn books on to read your reading lists.")
		return nil
	}
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.AppendHeader(table.Row{"ID", "Title", "Kind", "Volumes", "Missing", "On", "Auto-download", "Folder", "Next search"})
	for _, b := range titles {
		next := ""
		if b.NextSearchAt != nil {
			next = b.NextSearchAt.Local().Format("2006-01-02 15:04")
		}
		t.AppendRow(table.Row{b.MediaID, bookTitle(b), bookKindLabel(b.Kind), bookVolumes(b.Media), volumeList(b.Missing), bookOn(b), onOff(b.AutoDownloads), bookRoot(b), next})
	}
	t.Render()
	if st.ListsReadAt != nil {
		fmt.Printf("Reading lists read at %s\n", st.ListsReadAt.Local().Format("2006-01-02 15:04"))
	}
	return nil
}

// onAccounts says whether the title is on one of the accounts' reading lists (all when none named).
// A bare USER matches it on either source.
func onAccounts(b daemon.BookView, accounts []string) bool {
	if len(accounts) == 0 {
		return true
	}
	for _, want := range accounts {
		for _, l := range b.Lists {
			_, user, _ := strings.Cut(l.Account, ":")
			if strings.EqualFold(l.Account, want) || strings.EqualFold(user, want) {
				return true
			}
		}
	}
	return false
}

// bookOn says where the title is followed from: by hand, and the reading lists it is on.
func bookOn(b daemon.BookView) string {
	var on []string
	if b.ByHand {
		on = append(on, "by hand")
	}
	for _, l := range b.Lists {
		on = append(on, l.Account)
	}
	return strings.Join(on, ", ")
}

func handleBooksSearch(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "books search <term>"); err != nil {
		return err
	}
	results, err := getClient().SearchBooks(strings.Join(c.Args().Slice(), " "))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(results)
		return nil
	}
	if len(results) == 0 {
		fmt.Println("Nothing found (terms under 3 letters search nothing).")
		return nil
	}
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.AppendHeader(table.Row{"ID", "Title", "Kind", "Year", "Status", "Volumes", "From", ""})
	for _, r := range results {
		year := ""
		if r.StartDate.Year != nil {
			year = strconv.Itoa(*r.StartDate.Year)
		}
		followed := ""
		if r.Followed {
			followed = "followed"
		}
		t.AppendRow(table.Row{r.Id, r.Name(), bookKindLabel(r.Kind), year, r.Status, bookVolumes(&r.BookMedia), r.Source, followed})
	}
	t.Render()
	return nil
}

func handleBooksAdd(_ context.Context, c *cli.Command) error {
	var view *daemon.BookView
	var err error
	if name := strings.TrimSpace(c.String("name")); name != "" {
		if c.Args().Len() > 0 {
			return fmt.Errorf("books add takes an id or --name, not both")
		}
		view, err = getClient().AddBookByName(name, strings.ReplaceAll(c.String("kind"), "-", "_"))
	} else {
		if err := requireArgs(c, 1, "books add <id>"); err != nil {
			return err
		}
		id, perr := parsePositiveInt(c.Args().Get(0), "id")
		if perr != nil {
			return perr
		}
		view, err = getClient().AddBook(id)
	}
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(view)
		return nil
	}
	fmt.Printf("Following %s (%s)\n", bookTitle(*view), bookKindLabel(view.Kind))
	return nil
}

func handleBooksShow(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "books show <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	view, err := getClient().Book(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(view)
		return nil
	}
	printBook(*view)
	return nil
}

func handleBooksRemove(_ context.Context, c *cli.Command) error {
	if err := requireYes(c); err != nil {
		return err
	}
	if err := requireArgs(c, 1, "books remove <id> --yes"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	if err := getClient().RemoveBook(id); err != nil {
		return mapClientError(err)
	}
	return printMessage("Title removed; its downloaded volumes stay", "Title removed")
}

func handleBooksCandidates(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "books candidates <id> [--query TEXT]"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	list, err := getClient().BookCandidates(id, c.String("query"))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(list)
		return nil
	}
	if len(list) == 0 {
		fmt.Println("No release found on Nyaa's Literature (English-translated). Try --query with another name.")
		return nil
	}
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.AppendHeader(table.Row{"Nyaa ID", "Release", "Volumes", "Chapters", "Size", "Seeders"})
	for _, r := range list {
		t.AppendRow(table.Row{r.NyaaID, r.Name, ranges(r.Release.Volumes, r.Release.Unmarked), ranges(r.Release.Chapters, nil), gibString(r.Size), r.Seeders})
	}
	t.Render()
	return nil
}

func handleBooksCandidate(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "books candidate <id> <nyaa-id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	nyaaID, err := parsePositiveInt(c.Args().Get(1), "nyaa-id")
	if err != nil {
		return err
	}
	out, err := getClient().BookCandidateFiles(id, nyaaID)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(out)
		return nil
	}
	if out.Release != nil {
		fmt.Printf("%s (%s, %s seeders)\n", out.Release.Name, gibString(out.Release.Size), out.Release.Seeders)
	}
	fmt.Printf("Kind: %s\n", strings.ReplaceAll(out.Kind, "_", " "))
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.AppendHeader(table.Row{"Take", "File", "Format", "Volumes", "Chapters", "Size"})
	for _, f := range out.Files {
		take := ""
		if f.Ticked {
			take = "yes"
		}
		t.AppendRow(table.Row{take, f.Name, f.Format, ranges(f.Volumes, f.Unmarked), ranges(f.Chapters, nil), gibString(f.SizeBytes)})
	}
	t.Render()
	return nil
}

func handleBooksDownload(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "books download <id> <nyaa-id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	nyaaID, err := parsePositiveInt(c.Args().Get(1), "nyaa-id")
	if err != nil {
		return err
	}
	req := daemon.BookDownloadRequest{NyaaID: nyaaID, Magnet: c.String("magnet"), Name: c.String("name"), SkipFiles: c.StringSlice("skip-file")}
	if len(req.SkipFiles) == 0 {
		req.SkipFiles = nil
	}
	rec, err := getClient().DownloadBook(id, req)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(rec)
		return nil
	}
	fmt.Printf("Downloading %s: %d files, %s", rec.Release, len(rec.Files), gibString(rec.SizeBytes))
	if v := ranges(rec.Volumes, nil); v != "" {
		fmt.Printf(", volumes %s", v)
	}
	fmt.Println()
	return nil
}

// ranges writes volume or chapter ranges, "1-3, 5"; the unmarked numbers follow with a "?".
func ranges(marked, unmarked []nyaa.NumberRange) string {
	var parts []string
	for _, r := range marked {
		parts = append(parts, r.String())
	}
	for _, r := range unmarked {
		parts = append(parts, r.String()+"?")
	}
	return strings.Join(parts, ", ")
}

func handleBooksGetNow(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "books get-now <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	out, err := getClient().GetBookNow(id)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(out)
		return nil
	}
	for _, r := range out.Added {
		fmt.Printf("Added: %s\n", r)
	}
	if len(out.Added) == 0 {
		fmt.Println("Nothing new to download.")
	}
	if len(out.Missing) > 0 {
		fmt.Printf("Still missing: volumes %s\n", volumeList(out.Missing))
	}
	if out.Error != "" {
		fmt.Printf("Stopped early: %s\n", out.Error)
	}
	return nil
}

// volumeList writes volume numbers as ranges: 1-3, 5.
func volumeList(vols []int) string {
	var parts []string
	for i := 0; i < len(vols); {
		j := i
		for j+1 < len(vols) && vols[j+1] == vols[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", vols[i], vols[j]))
		} else {
			parts = append(parts, strconv.Itoa(vols[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

func handleBooksSettingsAutoDownload(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "books settings auto-download <id> on|off|default"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	value := c.Args().Get(1)
	return updateBookSettings(id, daemon.BookSettings{AutoDownload: &value})
}

func handleBooksSettingsRoot(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 2, "books settings root <id> <name>|none"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	name := c.Args().Get(1)
	if name == "none" {
		name = ""
	}
	return updateBookSettings(id, daemon.BookSettings{Root: &name})
}

func updateBookSettings(id int, s daemon.BookSettings) error {
	view, err := getClient().UpdateBookSettings(id, s)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(view)
		return nil
	}
	printBook(*view)
	return nil
}

func printBook(b daemon.BookView) {
	source := "AniList"
	if files.IsOwnBookID(b.MediaID) {
		source = "id"
	}
	fmt.Printf("%s (%s %d)\n", bookTitle(b), source, b.MediaID)
	fmt.Printf("Kind: %s\n", bookKindLabel(b.Kind))
	if b.Media != nil {
		if b.Media.Status != "" {
			fmt.Printf("Status: %s\n", b.Media.Status)
		}
		fmt.Printf("Volumes: %s\n", bookVolumes(b.Media))
	}
	if len(b.OwnedVolumes) > 0 {
		fmt.Printf("Volumes downloaded: %s\n", ranges(b.OwnedVolumes, nil))
	}
	for _, d := range b.Downloads {
		fmt.Printf("  %s — %s (%.0f%%), %d files\n", d.Release, d.State, d.Progress*100, len(d.Files))
	}
	if b.ByHand {
		fmt.Printf("Added by hand: %s\n", b.AddedAt.Local().Format("2006-01-02"))
	}
	for _, l := range b.Lists {
		fmt.Printf("On %s: %s, %d volumes and %d chapters read\n", l.Account, strings.ToLower(l.Status), l.ProgressVolumes, l.Progress)
	}
	own := "default"
	if b.AutoDownload != nil {
		own = "its own"
	}
	fmt.Printf("Auto-download: %s (%s)\n", onOff(b.AutoDownloads), own)
	fmt.Printf("Folder: %s\n", bookRoot(b))
}

func bookTitle(b daemon.BookView) string {
	if b.Media != nil {
		return b.Media.Name()
	}
	return b.Name
}

func bookKindLabel(kind string) string {
	if kind == anilist.BookKindLightNovel {
		return "light novel"
	}
	return "manga"
}

// bookVolumes is AniList's volume count, which it sets once the title is finished.
func bookVolumes(m *anilist.BookMedia) string {
	if m == nil || m.Volumes == nil || *m.Volumes == 0 {
		return "?"
	}
	return strconv.Itoa(*m.Volumes)
}

func bookRoot(b daemon.BookView) string {
	if b.Root == nil {
		return "fill order"
	}
	return *b.Root
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func handleBooksDaily(_ context.Context, c *cli.Command) error {
	view, err := getClient().BookDaily()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(view)
		return nil
	}
	if !view.Enabled {
		fmt.Println("The daily scan is off (config set book_daily_scan true; books_enabled must be on too).")
	}
	if view.Last == nil {
		fmt.Println("No scan yet: the first one runs after the next daily sweep.")
		return nil
	}
	fmt.Printf("Last scan %s, of the sweep read %s", view.Last.At.Local().Format("2006-01-02 15:04"), view.Last.SweepReadAt.Local().Format("2006-01-02 15:04"))
	if view.Waiting {
		fmt.Print(" (judges it again soon: Nyaa or AniList couldn't be read)")
	}
	fmt.Println()
	if len(view.Last.Releases) == 0 {
		fmt.Println("The sweep had no new English Literature upload.")
		return nil
	}
	t := table.NewWriter()
	t.SetOutputMirror(os.Stdout)
	t.AppendHeader(table.Row{"Verdict", "Release", "Size", "Title", "Why"})
	for _, r := range view.Last.Releases {
		title := r.Title
		if r.MediaID != 0 {
			title = fmt.Sprintf("%s (%d)", r.Title, r.MediaID)
		}
		t.AppendRow(table.Row{r.Verdict, r.Name, foundSize(r.SizeBytes), title, r.Reason})
	}
	t.Render()
	return nil
}

func handleBooksPastScan(_ context.Context, c *cli.Command) error {
	st, err := getClient().BookPastScan()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	if st.StartedAt == nil {
		fmt.Println("No past scan since the daemon started. Start one with `books past-scan start`.")
		return nil
	}
	state := "running"
	if !st.Running {
		state = pastScanEndText(st.End)
		if st.Error != "" {
			state += ": " + st.Error
		}
	}
	query := "the whole category"
	if st.Request != nil && st.Request.Query != "" {
		query = fmt.Sprintf("%q", st.Request.Query)
	}
	fmt.Printf("Past scan started %s, %s (%s)\n", st.StartedAt.Local().Format("2006-01-02 15:04"), query, state)
	if st.Request != nil {
		fmt.Printf("Pages %d of %d, %d judged, %d taken (%s of %s)\n", st.PagesRead, st.Request.Pages, st.Judged, st.Taken,
			foundSize(st.TakenBytes), gibString(int64(st.Request.MaxGB*(1<<30))))
	}
	var shown []files.BookScanRelease
	for _, r := range st.Releases {
		if r.Verdict != "skipped" {
			shown = append(shown, r)
		}
	}
	if len(shown) > 0 {
		t := table.NewWriter()
		t.SetOutputMirror(os.Stdout)
		t.AppendHeader(table.Row{"Verdict", "Release", "Size", "Title", "Why"})
		for _, r := range shown {
			title := r.Title
			if r.MediaID != 0 {
				title = fmt.Sprintf("%s (%d)", r.Title, r.MediaID)
			}
			t.AppendRow(table.Row{r.Verdict, r.Name, foundSize(r.SizeBytes), title, r.Reason})
		}
		t.Render()
	}
	if len(st.Skipped) > 0 {
		reasons := make([]string, 0, len(st.Skipped))
		for reason := range st.Skipped {
			reasons = append(reasons, reason)
		}
		sort.Slice(reasons, func(i, k int) bool { return st.Skipped[reasons[i]] > st.Skipped[reasons[k]] })
		fmt.Println("Skipped:")
		for _, reason := range reasons {
			fmt.Printf("  %5d  %s\n", st.Skipped[reason], reason)
		}
	}
	return nil
}

// pastScanEndText is how a past scan ended, in words.
func pastScanEndText(end string) string {
	switch end {
	case daemon.PastScanEndFinished:
		return "finished: no more releases with enough seeders"
	case daemon.PastScanEndPages:
		return "finished: read the pages asked"
	case daemon.PastScanEndBudget:
		return "finished: its size budget is spent"
	case daemon.PastScanEndStopped:
		return "stopped"
	case daemon.PastScanEndError:
		return "failed"
	}
	return end
}

func handleBooksPastScanStart(_ context.Context, c *cli.Command) error {
	req := daemon.PastScanRequest{Query: c.String("query"), Pages: int(c.Int("pages")), MinSeeders: int(c.Int("min-seeders")), MaxGB: c.Float("max-gb")}
	started, err := getClient().StartBookPastScan(req)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(started)
		return nil
	}
	fmt.Printf("Past scan started: up to %d pages, fewest seeders %d, up to %g GiB. `books past-scan` shows it.\n",
		started.Pages, started.MinSeeders, started.MaxGB)
	return nil
}

func handleBooksPastScanStop(_ context.Context, c *cli.Command) error {
	stopped, err := getClient().StopBookPastScan()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(map[string]bool{"stopped": stopped})
		return nil
	}
	if stopped {
		fmt.Println("Stopping the past scan after the release it is on.")
	} else {
		fmt.Println("No past scan is running.")
	}
	return nil
}
