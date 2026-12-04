package files

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ParseEpisodes reads the old downloaded_episodes file, JSONL (one JSON object per line), for its
// one-time import into the downloaded_episodes table (decisions/218).
//
// The legacy text format (`id:hash:name`) was REMOVED along with EpisodeStruct.EpisodeID: it
// did not load anime id or episode number, which are exactly the key of an episode today
// (see decisions/052). A record like that cannot be identified, so supporting the
// format would only produce colliding (0,0) keys.
func ParseEpisodes(content string) ([]EpisodeStruct, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return []EpisodeStruct{}, nil
	}

	var episodes []EpisodeStruct
	for lineNum, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		var episode EpisodeStruct
		if err := json.Unmarshal([]byte(line), &episode); err != nil {
			return nil, fmt.Errorf("line %d: failed to parse JSON: %w", lineNum+1, err)
		}

		episodes = append(episodes, episode)
	}

	return episodes, nil
}
