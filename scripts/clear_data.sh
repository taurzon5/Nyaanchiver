#!/bin/bash
# Wipes the daemon's local STATE, keeping config.json (the user's settings).
# The state is state.db (internal/state, every store's table) with its -wal/-shm files, the log
# and the root id file; the other names are the JSON state files of versions before state.db.
#
# Not cleared: config.json, the <name>.migrated backups of the JSON import, and the download
# folder's own .aad_root marker (it lives inside the library, not here — delete the folder itself
# if you want a full reset).

set -u

DIR="${HOME}/.nyaanchiver"
# The folder from before the rename, when no daemon has started since to move it (decisions/227).
[ ! -d "$DIR" ] && [ -d "${HOME}/.autoAnimeDownloader" ] && DIR="${HOME}/.autoAnimeDownloader"

for f in \
	state.db \
	state.db-wal \
	state.db-shm \
	daemon.log \
	downloaded_episodes \
	blocked_episodes \
	anime_settings \
	standalone_animes \
	pending_jobs.json \
	session.db \
	queue.json \
	download_root.id
do
	rm -f "$DIR/$f"
done

echo "Cleared daemon state in $DIR (config.json kept)."
