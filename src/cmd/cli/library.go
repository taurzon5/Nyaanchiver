package main

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"
)

// libraryCommand is `library`: `library adopt` confirms that the folder at completed_anime_path is
// the new library when the check holds it as not the library on record (decisions/290).
func libraryCommand() *cli.Command {
	return &cli.Command{
		Name:  "library",
		Usage: "Act on the library folder",
		Commands: []*cli.Command{
			{
				Name:  "adopt",
				Usage: "Make the folder at the library's path your new library",
				Description: "When the library folder has lost its .aad_root marker, the check stops and nothing\n" +
					"downloads: its drive may not be mounted (qBittorrent may have recreated the folder on the\n" +
					"empty mount point), or you replaced the library. Only if you replaced it on purpose, this\n" +
					"makes that folder the library: the next check (started now) clears the old library's\n" +
					"paths from the episode records, and finished downloads that were in it show as File not\n" +
					"found until you redownload them. If its drive just isn't mounted, mount it instead.",
				Flags: []cli.Flag{yesFlag()},
				Action: func(_ context.Context, c *cli.Command) error {
					if err := requireYes(c); err != nil {
						return err
					}
					res, err := getClient().AdoptLibrary()
					if err != nil {
						return mapClientError(err)
					}
					if outputJSON {
						outputJSONResponse(res)
						return nil
					}
					fmt.Printf("%s is now the library; a check started.\n", res.Path)
					return nil
				},
			},
		},
	}
}
