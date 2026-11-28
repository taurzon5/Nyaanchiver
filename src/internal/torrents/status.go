package torrents

// Status slugs the rest of the code needs to compare by name. qbitStatusSlug maps qBittorrent's
// states onto them; they are a contract with the web UI (src/lib/utils/torrentStatus.ts).
const (
	StatusStopped = "stopped"
	StatusQueued  = "queued"
	// StatusDownloading and StatusDownloadingMetadata are the two states in which the torrent is
	// actually trying to talk to the swarm — and therefore the only ones in which "zero peers" is a
	// symptom of trouble, not just of not having started (see daemon.dropStalledTorrents).
	StatusDownloading         = "downloading"
	StatusDownloadingMetadata = "downloading_metadata"
	// StatusMoving is a finished staged torrent whose files qBittorrent is moving from the
	// incomplete folder into the library (decisions/145).
	StatusMoving = "moving"
)
