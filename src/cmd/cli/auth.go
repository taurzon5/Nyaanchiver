package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/taurzon5/Nyaanchiver/src/internal/auth"
	"github.com/urfave/cli/v3"
)

// apiKeyFlag is --api-key (or NYAANCHIVER_API_KEY).
var apiKeyFlag string

// resolveAPIKey is the key the CLI sends (decisions/234): --api-key or NYAANCHIVER_API_KEY first;
// else, when the endpoint is this machine, the key in the daemon's auth.json, which only the
// daemon's user (or root) can read. A remote endpoint never gets this machine's key: it may be
// another daemon.
func resolveAPIKey() string {
	if k := strings.TrimSpace(apiKeyFlag); k != "" {
		return k
	}
	if !endpointIsLocal(apiEndpoint) {
		return ""
	}
	dir, err := localDataDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, auth.FileName))
	if err != nil {
		return ""
	}
	var rec struct {
		APIKey string `json:"api_key"`
	}
	if json.Unmarshal(data, &rec) != nil {
		return ""
	}
	return rec.APIKey
}

func endpointIsLocal(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// signInHint is added to an AUTH_REQUIRED error: how the CLI signs in.
const signInHint = "The CLI signs in with the API key: pass --api-key or set NYAANCHIVER_API_KEY " +
	"(the web UI's Account page, under More, shows it). On the daemon's machine it reads the key itself, when run as the " +
	"daemon's user or root."

func authCommand() *cli.Command {
	return &cli.Command{
		Name:  "auth",
		Usage: "The app's login: create the account, change the password, the API key, who must sign in",
		Description: "The web UI and the API need a sign-in. The CLI sends the API key: --api-key, or\n" +
			"NYAANCHIVER_API_KEY, or, on the daemon's machine, the key in the daemon's auth.json.\n" +
			"Forgot the password? Run `nyaanchiver auth password` on the daemon's machine as its user or root.",
		Commands: []*cli.Command{
			{
				Name:   "status",
				Usage:  "Show whether the account exists, how this CLI is signed in, and who must sign in",
				Action: handleAuthStatus,
			},
			{
				Name:  "setup",
				Usage: "Create the login account (once)",
				Description: "Reads the password from standard input (piped, or typed after the prompt, where it\n" +
					"is shown as you type). From another machine, pass --setup-code with the code in the\n" +
					"daemon's log (the line that starts with \"No login account yet\").",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "username", Usage: "The account's name", Required: true},
					&cli.StringFlag{Name: "setup-code", Usage: "The setup code from the daemon's log (another machine only)"},
				},
				Action: handleAuthSetup,
			},
			{
				Name:  "password",
				Usage: "Set a new password (signs every browser out)",
				Description: "Reads the new password from standard input (piped, or typed after the prompt, where\n" +
					"it is shown as you type). The API key is enough: the current password isn't asked.",
				Action: handleAuthPassword,
			},
			{
				Name:      "mode",
				Usage:     "Show or set who must sign in: enabled (everyone) or disabled_for_local (not this machine)",
				ArgsUsage: "[enabled|disabled_for_local]",
				Action:    handleAuthMode,
			},
			{
				Name:  "api-key",
				Usage: "Show the API key, or make a new one",
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "regenerate", Usage: "Make a new key; the old one stops working at once (needs --yes)"},
					&cli.BoolFlag{Name: "yes", Usage: "Confirm --regenerate: every script and CLI using the old key needs the new one"},
				},
				Action: handleAuthAPIKey,
			},
		},
	}
}

func readSecret(prompt string) (string, error) {
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprint(os.Stderr, prompt+" (shown as you type): ")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("no password on standard input")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func handleAuthStatus(_ context.Context, _ *cli.Command) error {
	st, err := getClient().AuthStatus()
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	if !st.Enabled {
		fmt.Println("This daemon has no login")
		return nil
	}
	if !st.Account {
		fmt.Println("No account yet: create it with `nyaanchiver auth setup --username <name>`")
		return nil
	}
	if !st.Authorized {
		fmt.Println("Account exists; this CLI is not signed in. " + signInHint)
		return nil
	}
	fmt.Printf("Account: %s\nSigned in with: %s\nWho must sign in: %s\n", st.Username, st.Via, st.Mode)
	return nil
}

func handleAuthSetup(_ context.Context, c *cli.Command) error {
	password, err := readSecret("Password")
	if err != nil {
		return err
	}
	if _, err := getClient().AuthSetup(c.String("username"), password, c.String("setup-code")); err != nil {
		return mapClientError(err)
	}
	return printMessage("Account created. The API key is on the web UI's Account page, or `nyaanchiver auth api-key`.", "Account created")
}

func handleAuthPassword(_ context.Context, _ *cli.Command) error {
	password, err := readSecret("New password")
	if err != nil {
		return err
	}
	if err := mapClientError(getClient().AuthChangePassword("", password)); err != nil {
		return err
	}
	return printMessage("Password changed; every browser was signed out", "Password changed")
}

func handleAuthMode(_ context.Context, c *cli.Command) error {
	client := getClient()
	if c.Args().Len() == 0 {
		st, err := client.AuthSettings()
		if err != nil {
			return mapClientError(err)
		}
		if outputJSON {
			outputJSONResponse(st)
			return nil
		}
		fmt.Println(st.Mode)
		return nil
	}
	mode := c.Args().First()
	if mode != auth.ModeEnabled && mode != auth.ModeDisabledForLocal {
		return &cliError{exitCode: 2, code: "INVALID_MODE", message: fmt.Sprintf("mode must be %s or %s", auth.ModeEnabled, auth.ModeDisabledForLocal)}
	}
	st, err := client.SetAuthMode(mode)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(st)
		return nil
	}
	fmt.Println("Who must sign in: " + st.Mode)
	return nil
}

func handleAuthAPIKey(_ context.Context, c *cli.Command) error {
	client := getClient()
	var key string
	var err error
	if c.Bool("regenerate") {
		// It can't be undone, and the web UI asks first too (decisions/104).
		if err := requireYes(c); err != nil {
			return err
		}
		key, err = client.RegenerateAPIKey()
	} else {
		key, err = client.AuthAPIKey()
	}
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(map[string]string{"api_key": key})
		return nil
	}
	fmt.Println(key)
	return nil
}
