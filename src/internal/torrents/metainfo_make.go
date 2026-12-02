package torrents

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// MetafileEntry is one file of a torrent MakeMetafile builds.
type MetafileEntry struct {
	// Path is the file's path inside the torrent ("Sub/E02.mkv"); a single entry whose Path is the
	// torrent's name makes a single-file torrent.
	Path string
	Data []byte
}

// MakeMetafile builds a .torrent file over entries, for the tests and the Nyaa mock: the real
// files' pieces hashed, so a file on disk with the same bytes verifies against it.
func MakeMetafile(name string, pieceLength int, entries []MetafileEntry) []byte {
	var stream []byte
	for _, e := range entries {
		stream = append(stream, e.Data...)
	}
	var pieces strings.Builder
	for i := 0; i < len(stream); i += pieceLength {
		sum := sha1.Sum(stream[i:min(i+pieceLength, len(stream))])
		pieces.Write(sum[:])
	}
	info := map[string]any{"name": name, "piece length": pieceLength, "pieces": pieces.String()}
	if len(entries) == 1 && entries[0].Path == name {
		info["length"] = len(entries[0].Data)
	} else {
		list := make([]any, 0, len(entries))
		for _, e := range entries {
			var parts []any
			for _, p := range strings.Split(e.Path, "/") {
				parts = append(parts, p)
			}
			list = append(list, map[string]any{"length": len(e.Data), "path": parts})
		}
		info["files"] = list
	}
	return []byte("d8:announce14:http://tracker4:info" + bencodeValue(info) + "e")
}

// metafileInfoHash is the info hash of a file MakeMetafile built, without parsing it.
func metafileInfoHash(data []byte) string {
	s := string(data)
	start := strings.Index(s, "4:info") + len("4:info")
	sum := sha1.Sum([]byte(s[start : len(s)-1]))
	return hex.EncodeToString(sum[:])
}

func bencodeValue(v any) string {
	switch x := v.(type) {
	case int:
		return fmt.Sprintf("i%de", x)
	case int64:
		return fmt.Sprintf("i%de", x)
	case string:
		return fmt.Sprintf("%d:%s", len(x), x)
	case []any:
		var b strings.Builder
		b.WriteString("l")
		for _, e := range x {
			b.WriteString(bencodeValue(e))
		}
		b.WriteString("e")
		return b.String()
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("d")
		for _, k := range keys {
			b.WriteString(bencodeValue(k) + bencodeValue(x[k]))
		}
		b.WriteString("e")
		return b.String()
	}
	panic(fmt.Sprintf("bencode: %T", v))
}
