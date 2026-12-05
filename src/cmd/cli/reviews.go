package main

import (
	"context"
	"fmt"
	"github.com/taurzon5/Nyaanchiver/src/internal/api"

	"github.com/urfave/cli/v3"
)

// Releases held for review (decisions/172): a name close to an anime's title without matching it
// is never downloaded on its own.
func reviewsCommand() *cli.Command {
	return &cli.Command{
		Name:  "reviews",
		Usage: "List, accept or reject the releases held for review",
		Description: "A release whose name is close to an anime's title without matching it (one word off)\n" +
			"is held here instead of downloaded. Accept downloads it and keeps its title as a name of\n" +
			"the anime, so the next release named that way downloads on its own. Reject takes it off the\n" +
			"list; --release keeps that release out, --title keeps every release with its title out,\n" +
			"neither lets the next search hold it again. With no subcommand, lists every held release.\n\n" +
			"A large download (kind \"large\") matched outright but is over ask_first_above_gb: its\n" +
			"episodes wait here for your OK. Accept downloads it; skip (reject --release) keeps it out,\n" +
			"so the next release for those episodes goes.",
		Action: handleReviewsList,
		Commands: []*cli.Command{
			{
				Name:   "list",
				Usage:  "List the held releases, newest first",
				Flags:  []cli.Flag{&cli.IntFlag{Name: "anime", Usage: "Only this anime's (AniList media id); also lists its remembered rejections"}},
				Action: handleReviewsList,
			},
			{
				Name:      "accept",
				Usage:     "Download a held release and keep its title as a name of the anime",
				ArgsUsage: "<id>",
				Action:    handleReviewsAccept,
			},
			{
				Name:      "reject",
				Usage:     "Take a held release off the list",
				ArgsUsage: "<id>",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "release", Usage: "Never hold this release again for the anime"},
					&cli.BoolFlag{Name: "title", Usage: "Never hold a release with this title again for the anime"},
				},
				Action: handleReviewsReject,
			},
			{
				Name:      "skip",
				Usage:     "Skip a held release for good: the next candidate for its episodes goes",
				ArgsUsage: "<id>",
				Action:    handleReviewsSkip,
			},
			{
				Name:      "unreject",
				Usage:     "Undo a remembered rejection, so the release or title may be held again",
				ArgsUsage: "<anime-id>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "name", Usage: "The rejected release's name, as `reviews list --anime` shows it"},
					&cli.StringFlag{Name: "title", Usage: "The rejected title, as `reviews list --anime` shows it"},
				},
				Action: handleReviewsUnreject,
			},
		},
	}
}

func handleReviewsList(_ context.Context, c *cli.Command) error {
	resp, err := getClient().GetReviews(c.Int("anime"))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON || c.Int("anime") == 0 {
		if outputJSON {
			return printValue(resp, "")
		}
		return printValue(resp.Held, "Nothing is held for review")
	}
	if err := printValue(resp.Held, "Nothing is held for review for this anime"); err != nil {
		return err
	}
	if len(resp.Rejected) > 0 {
		fmt.Println("\nRemembered rejections:")
		return printValue(resp.Rejected, "")
	}
	return nil
}

func handleReviewsAccept(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "reviews accept <id>"); err != nil {
		return err
	}
	resp, err := getClient().AcceptReview(c.Args().Get(0))
	if err != nil {
		return mapClientError(err)
	}
	msg := fmt.Sprintf("Downloading: %d episode(s) recorded", resp.Episodes)
	if resp.Alias != "" {
		msg += fmt.Sprintf("; %q is now a name of the anime", resp.Alias)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	return printMessage(msg, msg)
}

func handleReviewsReject(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "reviews reject <id> [--release] [--title]"); err != nil {
		return err
	}
	resp, err := getClient().RejectReview(c.Args().Get(0), api.ReviewRejectRequest{RememberRelease: c.Bool("release"), RememberTitle: c.Bool("title")})
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	msg := fmt.Sprintf("%d release(s) taken off the review list", resp.Removed)
	return printMessage(msg, msg)
}

// handleReviewsSkip is reject --release: what the web UI's Skip on a large download does
// (decisions/196).
func handleReviewsSkip(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "reviews skip <id>"); err != nil {
		return err
	}
	resp, err := getClient().RejectReview(c.Args().Get(0), api.ReviewRejectRequest{RememberRelease: true})
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		return printValue(resp, "")
	}
	return printMessage("Skipped: the next release for its episodes goes", "Skipped")
}

func handleReviewsUnreject(_ context.Context, c *cli.Command) error {
	if err := requireArgs(c, 1, "reviews unreject <anime-id> (--name <release> | --title <title>)"); err != nil {
		return err
	}
	id, err := parsePositiveInt(c.Args().Get(0), "anime id")
	if err != nil {
		return err
	}
	name, title := c.String("name"), c.String("title")
	if (name == "") == (title == "") {
		return fmt.Errorf("give exactly one of --name or --title")
	}
	if err := mapClientError(getClient().ForgetRejection(id, name, title)); err != nil {
		return err
	}
	return printMessage("Rejection undone", "Rejection undone")
}
