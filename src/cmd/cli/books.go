package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/jedib0t/go-pretty/v6/table"
	"github.com/urfave/cli/v3"

	"github.com/taurzon5/Nyaanchiver/src/internal/anilist"
	"github.com/taurzon5/Nyaanchiver/src/internal/daemon"
)

// booksCommand is `books`: the manga and light novels the app follows (the books spec, build
// step 3; decisions/229).
func booksCommand() *cli.Command {
	return &cli.Command{
		Name:  "books",
		Usage: "List and manage the manga and light novels the app follows",
		Description: "Book titles are AniList manga, one-shots and light novels, followed apart from anime.\n" +
			"Books are off until `config set books_enabled true`; titles can be added by hand either way.\n" +
			"Their volumes go to the download folders of kind books (`config set download_roots …`).",
		Flags: []cli.Flag{
			&cli.StringSliceFlag{Name: "account", Usage: "Only titles on this account's reading list: `USER` or SOURCE:USER (anilist:alice, mal:alice); repeat for several"},
			&cli.StringFlag{Name: "kind", Usage: "Only this kind: manga or light-novel"},
		},
		Action: handleBooks,
		Commands: []*cli.Command{
			{
				Name:      "search",
				Usage:     "Search AniList's manga, one-shots and light novels",
				ArgsUsage: "<term>",
				Action:    handleBooksSearch,
			},
			{
				Name:      "add",
				Usage:     "Follow a title by hand, by AniList id",
				ArgsUsage: "<id>",
				Action:    handleBooksAdd,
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
	t.AppendHeader(table.Row{"ID", "Title", "Kind", "Volumes", "On", "Auto-download", "Folder"})
	for _, b := range titles {
		t.AppendRow(table.Row{b.MediaID, bookTitle(b), bookKindLabel(b.Kind), bookVolumes(b.Media), bookOn(b), onOff(b.AutoDownloads), bookRoot(b)})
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
	t.AppendHeader(table.Row{"ID", "Title", "Kind", "Year", "Status", "Volumes", ""})
	for _, r := range results {
		year := ""
		if r.StartDate.Year != nil {
			year = strconv.Itoa(*r.StartDate.Year)
		}
		followed := ""
		if r.Followed {
			followed = "followed"
		}
		t.AppendRow(table.Row{r.Id, r.Name(), bookKindLabel(r.Kind), year, r.Status, bookVolumes(&r.BookMedia), followed})
	}
	t.Render()
	return nil
}

func handleBooksAdd(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "books add <id>"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "id")
	if err != nil {
		return err
	}
	view, err := getClient().AddBook(id)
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
	fmt.Printf("%s (AniList %d)\n", bookTitle(b), b.MediaID)
	fmt.Printf("Kind: %s\n", bookKindLabel(b.Kind))
	if b.Media != nil {
		fmt.Printf("Status: %s\n", b.Media.Status)
		fmt.Printf("Volumes: %s\n", bookVolumes(b.Media))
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
