// Package env reads the app's environment variables after the rename to Nyaanchiver:
// NYAANCHIVER_<NAME> first, then AAD_<NAME>, the name from before the rename, which keeps working
// until a later major (decisions/227). A leaf: it imports nothing from the project.
package env

import "os"

const (
	Prefix    = "NYAANCHIVER_"
	OldPrefix = "AAD_"
)

// Get returns NYAANCHIVER_<name>, or AAD_<name> when that one is empty.
func Get(name string) string {
	if v := os.Getenv(Prefix + name); v != "" {
		return v
	}
	return os.Getenv(OldPrefix + name)
}

// Names are the two variable names of name, the new one first: what urfave/cli's EnvVars takes.
func Names(name string) []string { return []string{Prefix + name, OldPrefix + name} }
