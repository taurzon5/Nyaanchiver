package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/urfave/cli/v3"
)

func updateCommand() *cli.Command {
	return &cli.Command{
		Name:  "update",
		Usage: "Show the installed and newest versions, and whether this install can update itself",
		Description: "The built-in updater (decisions/280): the daemon never replaces its own binary. It hands\n" +
			"the release's tag to the updater a Linux install.sh install put next to it\n" +
			"(nyaanchiver-update.path), which runs that release's own install.sh and restarts the app.\n" +
			"Elsewhere (Docker, Windows, an install without the updater) it says what to do instead.\n" +
			"Settings: update_channel and auto_update (`update settings`, or `config set`).",
		Action: handleUpdateStatus,
		Commands: []*cli.Command{
			{
				Name:  "install",
				Usage: "Install a newer release through the updater: the app restarts on it",
				Description: "Without --version, the newest release on the update channel. Never an older version.\n" +
					"The first start of the new version backs up the settings, the login and the records.\n" +
					"Follow it with `nyaanchiver update`.",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "version", Usage: "Release tag to install, e.g. v0.3.0 or v0.3.0-rc.1 (default: the newest on the channel)"},
					yesFlag(),
				},
				Action: handleUpdateInstall,
			},
			{
				Name:  "settings",
				Usage: "Set the update channel and auto-update (only the flags given change)",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "channel", Usage: "auto (follows the installed version: pre-release on an rc), stable or pre-release"},
					&cli.BoolFlag{Name: "auto-update", Usage: "Install the newest release on the channel once the daily check finds it (--auto-update=false turns it off)"},
				},
				Action: handleUpdateSettings,
			},
		},
	}
}

func handleUpdateStatus(_ context.Context, _ *cli.Command) error {
	st, err := getClient().GetUpdate()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	channel := st.Channel
	if st.ChannelSetting == "" {
		channel += " (automatic)"
	}
	newest := "none newer"
	switch {
	case !st.CheckForUpdates:
		newest = "unknown: the update check is off (check_for_updates)"
	case st.Latest != "":
		newest = "v" + st.Latest + "  " + st.LatestURL
	}
	auto := "off"
	if st.AutoUpdate {
		auto = "on"
	}
	updater := "not available: " + st.WhyNot
	if st.CanUpdate {
		updater = st.Mode + " install: `nyaanchiver update install --yes` installs a newer release"
	}
	fmt.Printf("Installed:    %s\n", st.Current)
	fmt.Printf("Channel:      %s\n", channel)
	fmt.Printf("Newest:       %s\n", newest)
	fmt.Printf("Auto-update:  %s\n", auto)
	fmt.Printf("Updater:      %s\n", updater)
	state := st.State
	if st.Requested != "" {
		state += " (" + st.Requested + ", waiting for the updater)"
	}
	fmt.Printf("State:        %s\n", state)
	if r := st.LastResult; r != nil {
		when := ""
		if r.FinishedAt != nil {
			when = " at " + r.FinishedAt.Local().Format("2006-01-02 15:04")
		} else if r.StartedAt != nil {
			when = " since " + r.StartedAt.Local().Format("2006-01-02 15:04")
		}
		fmt.Printf("Last update:  %s %s%s: %s\n", r.Tag, r.Status, when, r.Message)
		if out := strings.TrimSpace(r.Output); out != "" && (verbose || r.Status == "failed") {
			fmt.Println(out)
		}
	}
	return nil
}

func handleUpdateInstall(_ context.Context, c *cli.Command) error {
	if err := requireYes(c, "--version"); err != nil {
		return err
	}
	res, err := getClient().RequestUpdate(c.String("version"))
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(res)
		return nil
	}
	fmt.Printf("Update to %s requested: the updater installs it and restarts the app.\n", res.Tag)
	fmt.Printf("Release notes: %s\n", res.ReleaseURL)
	fmt.Println("Follow it with: nyaanchiver update")
	return nil
}

func handleUpdateSettings(_ context.Context, c *cli.Command) error {
	var body api.UpdateSettingsBody
	if c.IsSet("channel") {
		channel := strings.ToLower(strings.TrimSpace(c.String("channel")))
		switch channel {
		case "auto", "automatic":
			channel = ""
		case "stable", "pre-release":
		default:
			return &cliError{exitCode: 2, code: "INVALID_ARGS", message: "--channel must be auto, stable or pre-release"}
		}
		body.UpdateChannel = &channel
	}
	if c.IsSet("auto-update") {
		on := c.Bool("auto-update")
		body.AutoUpdate = &on
	}
	if body.UpdateChannel == nil && body.AutoUpdate == nil {
		return &cliError{exitCode: 2, code: "INVALID_ARGS", message: "give --channel, --auto-update or both"}
	}
	if err := mapClientError(getClient().UpdateUpdateSettings(body)); err != nil {
		return err
	}
	return printMessage("Update settings saved", "Update settings saved")
}
