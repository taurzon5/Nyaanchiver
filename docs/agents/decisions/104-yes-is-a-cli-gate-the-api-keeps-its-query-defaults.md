# 104. --yes is a CLI gate; the API keeps its query defaults

**The rule:** destructive CLI commands (`animes remove` / `redownload` / `delete` / `replace` /
`replace-episode`, `torrents delete`) refuse without `--yes`: exit 2, code `CONFIRMATION_REQUIRED`,
message lists the flags. No stdin, no prompt, no TTY check. After `--yes` they call the same
endpoints with the same query defaults (`parseBoolQueryParam`: missing → `false`). `--keep-data`,
`--block` and `--delete-episodes` map 1:1 onto those params; absent means `false`.

The web UI keeps its dialog. The API does not grow a confirmation parameter. An agent cannot hang
on stdin, and changing API defaults to match the web dialog would change the UI's "unchecked means
false" contract too.

**Not destructive, so no `--yes`:** `torrents redownload-missing`
([#140](140-redownloading-missing-files-adds-the-same-torrent.md)) deletes nothing — it makes
qBittorrent recheck each torrent in place and fetch only the files that are already gone. The web
UI's dialog there is for unticking torrents, not a confirmation.

**Amendment (see [#155](155-the-apps-blacklist-stops-checking-and-downloading.md)):** `animes remove`
now calls `DELETE /animes/{id}`, so its flags map by meaning, not name: `--delete-episodes` →
`delete_files`, and the new `--blacklist` → `blacklist`. Both still default to `false`, and the
command still needs `--yes`. `blacklist add` / `remove` delete nothing and take no `--yes`.

**Amendment (see [#165](165-a-torrents-files-are-chosen-with-qbittorrents-file.md)):** `torrents skip` joins the list: it deletes a skipped file that is
already on disk, so it refuses without `--yes` (optional `--block`). `torrents want` downloads
again and needs no `--yes`.

**Don't "fix" by:** prompting when stdin is not a TTY, defaulting `--yes` on in scripts, or adding
`confirm=true` to the API.

**Amendment (see [#208](208-find-again-keeps-the-old-release-until-the-new-one.md)):** `animes find-again` needs `--yes` too: it removes the old release
and its files once the new one is in the library. The web UI asks the same in a confirm dialog.

**Amendment (see [#229](229-book-titles-are-anilist-manga-media-kept-in-tables.md)):** `books remove` needs `--yes`, as `animes remove` does without its flags: it
deletes no file (a title's downloaded volumes stay), but it drops the title's record, and its own
settings (auto-download, books folder) go with it.

**Amendment (see [#280](280-the-daemon-never-replaces-its-own-binary-it-writes.md)):** `update install` needs `--yes`
too, though it deletes nothing: it restarts the app on another version, and that can't be undone
from the app, since the updater refuses to go back to an older one. The API's `POST /update` has no
confirmation parameter, as everywhere; the web UI asks in a confirm dialog with the version and its
release notes.
