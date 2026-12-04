package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

// foldersCommand is `folders`: the folders on the daemon's machine, as the Config page's folder
// picker shows them, and `folders create` for a new one.
func foldersCommand() *cli.Command {
	return &cli.Command{
		Name:      "folders",
		Usage:     "List the folders inside a folder on the daemon's machine, or create one",
		ArgsUsage: "[PATH]",
		Description: "Lists the folders inside PATH on the machine the daemon runs on (in Docker or an LXC, the\n" +
			"container's), as the Config page's folder picker does, and says whether the daemon can\n" +
			"write there. Hidden folders are left out. With no PATH, lists / (the drives on Windows).",
		Action: func(_ context.Context, c *cli.Command) error {
			return handleFoldersList(c.Args().First())
		},
		Commands: []*cli.Command{
			{
				Name:      "create",
				Usage:     "Create a folder in an existing one",
				ArgsUsage: "PATH",
				Action: func(_ context.Context, c *cli.Command) error {
					if c.Args().Len() != 1 {
						return fmt.Errorf("folders create takes one absolute PATH")
					}
					entry, err := getClient().CreateFolder(c.Args().First())
					if err != nil {
						return mapClientError(err)
					}
					if outputJSON {
						outputJSONResponse(entry)
						return nil
					}
					return printMessage("Created "+entry.Path, "Created "+entry.Path)
				},
			},
		},
	}
}

func handleFoldersList(path string) error {
	listing, err := getClient().ListFolders(path)
	if err != nil {
		return mapClientError(err)
	}
	if outputJSON {
		outputJSONResponse(listing)
		return nil
	}
	if listing.Path != "" {
		writable := "the daemon can write here"
		if !listing.Writable {
			writable = "the daemon can NOT write here"
		}
		fmt.Printf("%s (%s)\n", listing.Path, writable)
	}
	for _, f := range listing.Folders {
		fmt.Println("  " + f.Path)
	}
	if len(listing.Folders) == 0 {
		fmt.Println("  (no folders)")
	}
	if listing.Truncated {
		fmt.Println("  … more not shown")
	}
	return nil
}
