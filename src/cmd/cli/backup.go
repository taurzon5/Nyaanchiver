package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/api"
	"github.com/taurzon5/Nyaanchiver/src/internal/backup"
	processcli "github.com/taurzon5/Nyaanchiver/src/internal/cli"
	"github.com/taurzon5/Nyaanchiver/src/internal/instance"
	"github.com/taurzon5/Nyaanchiver/src/internal/state"
	"github.com/taurzon5/Nyaanchiver/src/internal/version"
	"github.com/urfave/cli/v3"
)

func backupCommand() *cli.Command {
	return &cli.Command{
		Name:  "backup",
		Usage: "Back up and restore the settings, the login and the records",
		Description: "A backup is one zip holding config.json, auth.json and state.db (decisions/261). The\n" +
			"daemon makes one every backup_interval_hours while something changed, before a new version\n" +
			"first runs, and before a restore. Settings: backup_enabled, backup_interval_hours,\n" +
			"backup_keep, backup_folder (`config set`).",
		Commands: []*cli.Command{
			{Name: "list", Usage: "List the backups, newest first", Action: handleBackupList},
			{Name: "create", Usage: "Back up now", Action: handleBackupCreate},
			{
				Name:      "download",
				Usage:     "Save a backup's zip here, to keep it elsewhere or move the app to another machine",
				ArgsUsage: "<name>",
				Flags:     []cli.Flag{&cli.StringFlag{Name: "out", Usage: "File to write (default: the backup's name)"}},
				Action:    handleBackupDownload,
			},
			{
				Name:      "restore-settings",
				Usage:     "Put a backup's config.json back while the daemon runs (a safety backup comes first)",
				ArgsUsage: "<name>",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "yes", Usage: "Confirm: the current settings are replaced"}},
				Action:    handleBackupRestoreSettings,
			},
			{
				Name:  "restore",
				Usage: "Restore a backup with the daemon stopped: settings, login and records",
				Description: "Run on the daemon's machine with the daemon stopped (it holds the records open). The\n" +
					"argument is a backup's name or a zip's path (one brought from another machine). What is\n" +
					"there now is backed up first and set aside, never deleted. --parts picks what comes back.",
				ArgsUsage: "<name or file.zip>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "parts", Value: "config,auth,state", Usage: "Comma-separated: config, auth, state"},
					&cli.BoolFlag{Name: "yes", Usage: "Confirm: the chosen parts are replaced"},
				},
				Action: handleBackupRestore,
			},
		},
	}
}

func recoveryCommand() *cli.Command {
	return &cli.Command{
		Name:  "recovery",
		Usage: "When config.json can't be read: see why, restore a backup of it, or start fresh",
		Description: "While config.json can't be read the daemon waits on its recovery page and answers\n" +
			"nothing else (decisions/261). The broken file is set aside, never deleted.",
		Commands: []*cli.Command{
			{Name: "status", Usage: "Say whether the daemon waits for recovery, why, and the backups of the settings", Action: handleRecoveryStatus},
			{
				Name:      "restore",
				Usage:     "Restore a backup's config.json and start",
				ArgsUsage: "<backup name>",
				Flags:     []cli.Flag{&cli.BoolFlag{Name: "yes", Usage: "Confirm"}},
				Action:    handleRecoveryRestore,
			},
			{
				Name:   "fresh",
				Usage:  "Start with default settings (the loop stays stopped until you start it)",
				Flags:  []cli.Flag{&cli.BoolFlag{Name: "yes", Usage: "Confirm"}},
				Action: handleRecoveryFresh,
			},
		},
	}
}

func formatBackup(b backup.Info) string {
	parts := strings.Join(b.Files, ", ")
	return fmt.Sprintf("%s  %s  %-14s %s  %.1f MB  [%s]", b.Name, b.CreatedAt.Local().Format("2006-01-02 15:04"), b.Reason, b.Version, float64(b.Size)/(1<<20), parts)
}

func handleBackupList(_ context.Context, _ *cli.Command) error {
	out, err := getClient().ListBackups()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(out)
		return nil
	}
	state := "on"
	if !out.Enabled {
		state = "off"
	}
	fmt.Printf("Backups %s: every %dh while something changed, keep %d, in %s\n", state, out.IntervalHours, out.Keep, out.Folder)
	if len(out.Backups) == 0 {
		fmt.Println("No backups yet")
	}
	for _, b := range out.Backups {
		fmt.Println(formatBackup(b))
	}
	return nil
}

func handleBackupCreate(_ context.Context, _ *cli.Command) error {
	b, err := getClient().CreateBackup()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(b)
		return nil
	}
	fmt.Println("Backed up: " + b.Path())
	return nil
}

func oneArg(c *cli.Command, what string) (string, error) {
	if c.Args().Len() != 1 {
		return "", &cliError{exitCode: 2, code: "INVALID_ARGS", message: "give the " + what}
	}
	return c.Args().First(), nil
}

func handleBackupDownload(_ context.Context, c *cli.Command) error {
	name, err := oneArg(c, "backup's name (`backup list`)")
	if err != nil {
		return err
	}
	out := c.String("out")
	if out == "" {
		out = name
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := getClient().DownloadBackup(name, f); err != nil {
		f.Close()
		_ = os.Remove(out)
		return mapClientError(err)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return printMessage("Saved "+out, "Saved")
}

func handleBackupRestoreSettings(_ context.Context, c *cli.Command) error {
	name, err := oneArg(c, "backup's name (`backup list`)")
	if err != nil {
		return err
	}
	if err := requireYes(c); err != nil {
		return err
	}
	out, err := getClient().RestoreBackupSettings(name)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(out)
		return nil
	}
	fmt.Printf("Settings restored from %s. What was there is in %s.\n", out.Restored, out.SafetyBackup)
	return nil
}

func parseParts(s string) ([]string, error) {
	names := map[string]string{"config": backup.PartConfig, "auth": backup.PartAuth, "state": backup.PartState}
	var parts []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		part, ok := names[p]
		if !ok {
			return nil, &cliError{exitCode: 2, code: "INVALID_ARGS", message: fmt.Sprintf("unknown part %q: config, auth or state", p)}
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return nil, &cliError{exitCode: 2, code: "INVALID_ARGS", message: "--parts names nothing"}
	}
	return parts, nil
}

// handleBackupRestore restores with the daemon stopped. It takes the data folder's lock for the
// whole restore, so no daemon starts in the middle of it (decisions/255, decisions/261).
func handleBackupRestore(_ context.Context, c *cli.Command) error {
	arg, err := oneArg(c, "backup's name or a zip's path")
	if err != nil {
		return err
	}
	parts, err := parseParts(c.String("parts"))
	if err != nil {
		return err
	}
	if err := requireYes(c, "--parts"); err != nil {
		return err
	}
	dir, err := localDataDir()
	if err != nil {
		return err
	}
	daemonRunning := &cliError{exitCode: 1, code: "DAEMON_RUNNING", message: "the daemon is running: stop it first (`nyaanchiver stop`), then restore. To put back only the settings while it runs: `backup restore-settings`"}
	// The lock answers for a daemon that takes it; daemon.pid for one from before the lock, which
	// Lock alone would not see (decisions/255).
	if running, _ := processcli.RunningIn(dir); running {
		return daemonRunning
	}
	release, err := instance.Lock(dir)
	if errors.Is(err, instance.ErrHeld) {
		return daemonRunning
	}
	if err != nil {
		return err
	}
	defer release()

	m := backup.New(dir, version.Version, func(dest string) error {
		db, ok, err := state.Existing(dir)
		if err != nil {
			return err
		}
		if !ok {
			return backup.ErrNoState
		}
		return db.SnapshotTo(dest)
	})
	settings := backup.Settings{}
	var b backup.Info
	if strings.HasSuffix(strings.ToLower(arg), ".zip") && fileExists(arg) {
		abs, _ := filepath.Abs(arg)
		b, err = backup.ReadInfo(abs)
	} else {
		b, err = m.Find(settings, arg)
	}
	if err != nil {
		return err
	}
	safety, err := m.Create(settings, backup.ReasonBeforeRestore)
	if err != nil {
		return fmt.Errorf("the safety backup before the restore failed, nothing was restored: %w", err)
	}
	// The safety backup opened state.db; closed before it is set aside (Windows refuses to rename an
	// open file).
	if err := state.Close(dir); err != nil {
		return fmt.Errorf("closing the database before the restore: %w", err)
	}
	done, err := m.RestoreOffline(b, parts)
	if err != nil {
		return fmt.Errorf("restored %v, then: %w (what was there is in %s)", done, err, safety.Path())
	}
	return printMessage(fmt.Sprintf("Restored %s from %s (made %s). What was there is in %s and set aside next to each file. Start the daemon.",
		strings.Join(done, ", "), b.Name, b.CreatedAt.Local().Format(time.DateTime), safety.Path()), "Restored")
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func handleRecoveryStatus(_ context.Context, _ *cli.Command) error {
	st, err := getClient().GetRecovery()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	if !st.Active {
		fmt.Println("config.json reads fine: nothing to recover")
		return nil
	}
	fmt.Println(st.Problem)
	if len(st.Backups) == 0 {
		fmt.Println("No backup holds the settings: fix the file by hand, or `nyaanchiver recovery fresh --yes`")
		return nil
	}
	fmt.Println("Backups of the settings (`nyaanchiver recovery restore <name> --yes`):")
	for _, b := range st.Backups {
		fmt.Println("  " + formatBackup(b))
	}
	return nil
}

func handleRecoveryRestore(_ context.Context, c *cli.Command) error {
	name, err := oneArg(c, "backup's name (`recovery status`)")
	if err != nil {
		return err
	}
	if err := requireYes(c); err != nil {
		return err
	}
	if err := mapClientError(getClient().ChooseRecovery(api.RecoveryRestore, name)); err != nil {
		return err
	}
	return printMessage("Settings restored; the daemon is starting. The broken file was set aside as config.json.broken-<time>.", "Restored")
}

func handleRecoveryFresh(_ context.Context, c *cli.Command) error {
	if err := requireYes(c); err != nil {
		return err
	}
	if err := mapClientError(getClient().ChooseRecovery(api.RecoveryFresh, "")); err != nil {
		return err
	}
	return printMessage("Starting with default settings; the loop stays stopped until you save the settings and start it. The broken file was set aside as config.json.broken-<time>.", "Started fresh")
}
