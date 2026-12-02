package torrents

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

// A .torrent file (BitTorrent v1 metainfo) is what ties a file on disk to its torrent when its name
// can't be trusted: it carries every file's exact length and the SHA-1 of every piece. Nyaa's
// listing and view page only show rounded sizes ("1.4 GiB"), so they narrow the candidates and this
// decides (decisions/215).

// MetaFile is one file of a torrent, in torrent order.
type MetaFile struct {
	// Path is the file's path as qBittorrent lists it with the Original content layout: "<torrent
	// name>/<path inside>" for a multi-file torrent, the name alone for a single-file one.
	Path   string `json:"path"`
	Length int64  `json:"length"`
	// Offset is where the file starts in the torrent's byte stream (the pieces span the files
	// back to back).
	Offset int64 `json:"offset"`
	// Pad marks a BEP 47 padding file: it takes room in the byte stream but is no file anyone has,
	// and qBittorrent doesn't list it.
	Pad bool `json:"pad,omitempty"`
}

// Metainfo is what the app reads from a .torrent file.
type Metainfo struct {
	InfoHash    string     `json:"info_hash"`
	Name        string     `json:"name"`
	PieceLength int64      `json:"piece_length"`
	Pieces      [][20]byte `json:"-"`
	Files       []MetaFile `json:"files"`
}

// TotalLength is the length of the torrent's byte stream, padding included.
func (m Metainfo) TotalLength() int64 {
	var n int64
	for _, f := range m.Files {
		n += f.Length
	}
	return n
}

// RealFiles are the torrent's files without padding, in torrent order: the list qBittorrent shows.
func (m Metainfo) RealFiles() []MetaFile {
	out := make([]MetaFile, 0, len(m.Files))
	for _, f := range m.Files {
		if !f.Pad {
			out = append(out, f)
		}
	}
	return out
}

// ErrNotV1Torrent is a metainfo without v1 piece hashes (a pure v2 torrent): nothing here can
// verify it.
var ErrNotV1Torrent = errors.New("the torrent has no v1 piece hashes")

// ParseMetainfo reads a .torrent file.
func ParseMetainfo(data []byte) (Metainfo, error) {
	d := bdecoder{data: data}
	top, err := d.value()
	if err != nil {
		return Metainfo{}, fmt.Errorf("not a torrent file: %w", err)
	}
	root, ok := top.(bdict)
	if !ok {
		return Metainfo{}, errors.New("not a torrent file: the top level is not a dictionary")
	}
	info, ok := root.m["info"].(bdict)
	if !ok {
		return Metainfo{}, errors.New("the torrent file has no info dictionary")
	}
	sum := sha1.Sum(data[info.start:info.end])
	m := Metainfo{InfoHash: hex.EncodeToString(sum[:])}

	m.Name = utf8Str(info.m, "name")
	if m.Name == "" {
		return Metainfo{}, errors.New("the torrent has no name")
	}
	pl, _ := info.m["piece length"].(int64)
	if pl <= 0 {
		return Metainfo{}, errors.New("the torrent has no piece length")
	}
	m.PieceLength = pl
	pieces, _ := info.m["pieces"].(string)
	if pieces == "" {
		return Metainfo{}, ErrNotV1Torrent
	}
	if len(pieces)%20 != 0 {
		return Metainfo{}, errors.New("the torrent's piece hashes are truncated")
	}
	m.Pieces = make([][20]byte, len(pieces)/20)
	for i := range m.Pieces {
		copy(m.Pieces[i][:], pieces[i*20:])
	}

	if length, ok := info.m["length"].(int64); ok {
		m.Files = []MetaFile{{Path: m.Name, Length: length}}
	} else {
		list, ok := info.m["files"].(blist)
		if !ok || len(list) == 0 {
			return Metainfo{}, errors.New("the torrent lists no files")
		}
		var offset int64
		for _, item := range list {
			f, ok := item.(bdict)
			if !ok {
				return Metainfo{}, errors.New("a file entry of the torrent is not a dictionary")
			}
			length, _ := f.m["length"].(int64)
			parts, _ := f.m["path.utf-8"].(blist)
			if len(parts) == 0 {
				parts, _ = f.m["path"].(blist)
			}
			segs := make([]string, 0, len(parts)+1)
			segs = append(segs, m.Name)
			for _, p := range parts {
				s, _ := p.(string)
				if s == "" || s == "." || s == ".." || strings.ContainsAny(s, "/\\") {
					return Metainfo{}, fmt.Errorf("the torrent has an unsafe file path segment %q", s)
				}
				segs = append(segs, s)
			}
			if len(segs) < 2 || length < 0 {
				return Metainfo{}, errors.New("a file entry of the torrent has no path or length")
			}
			attr, _ := f.m["attr"].(string)
			m.Files = append(m.Files, MetaFile{
				Path:   path.Join(segs...),
				Length: length,
				Offset: offset,
				Pad:    strings.Contains(attr, "p"),
			})
			offset += length
		}
	}
	want := (m.TotalLength() + m.PieceLength - 1) / m.PieceLength
	if int64(len(m.Pieces)) != want {
		return Metainfo{}, fmt.Errorf("the torrent has %d piece hashes for %d pieces", len(m.Pieces), want)
	}
	return m, nil
}

// utf8Str prefers the "<key>.utf-8" twin some old clients wrote next to a key in another encoding.
func utf8Str(m map[string]any, key string) string {
	if s, ok := m[key+".utf-8"].(string); ok && s != "" {
		return s
	}
	s, _ := m[key].(string)
	return s
}

// PiecesInside are the indexes of the pieces lying wholly inside f: hashing one reads f alone. The
// last piece of the torrent is shorter, and counts when it ends where f ends.
func (m Metainfo) PiecesInside(f MetaFile) []int {
	if f.Length == 0 {
		return nil
	}
	total := m.TotalLength()
	first := (f.Offset + m.PieceLength - 1) / m.PieceLength
	end := f.Offset + f.Length
	var out []int
	for i := first; i < int64(len(m.Pieces)); i++ {
		start := i * m.PieceLength
		stop := min(start+m.PieceLength, total)
		if stop > end {
			break
		}
		out = append(out, int(i))
	}
	return out
}

// VerifySample hashes up to n pieces lying wholly inside f — the first, the last and evenly spread
// between — reading them from diskPath, and reports whether every one matches. checked is how many
// were hashed: 0 when no piece lies wholly inside f (a file smaller than a piece that shares its
// pieces with its neighbours), which proves nothing either way.
func (m Metainfo) VerifySample(f MetaFile, diskPath string, n int) (checked int, ok bool, err error) {
	inside := m.PiecesInside(f)
	if len(inside) == 0 || n <= 0 {
		return 0, true, nil
	}
	file, err := os.Open(diskPath)
	if err != nil {
		return 0, false, err
	}
	defer file.Close()
	fi, err := file.Stat()
	if err != nil {
		return 0, false, err
	}
	if fi.Size() != f.Length {
		return 0, false, nil
	}
	buf := make([]byte, m.PieceLength)
	total := m.TotalLength()
	for _, i := range samplePieces(inside, n) {
		start := int64(i) * m.PieceLength
		size := min(m.PieceLength, total-start)
		if _, err := file.ReadAt(buf[:size], start-f.Offset); err != nil && !errors.Is(err, io.EOF) {
			return checked, false, err
		}
		checked++
		if sha1.Sum(buf[:size]) != m.Pieces[i] {
			return checked, false, nil
		}
	}
	return checked, true, nil
}

// samplePieces picks up to n of the pieces, the first and the last always among them.
func samplePieces(pieces []int, n int) []int {
	if len(pieces) <= n {
		return pieces
	}
	if n == 1 {
		return pieces[:1]
	}
	out := make([]int, 0, n)
	for k := 0; k < n; k++ {
		out = append(out, pieces[k*(len(pieces)-1)/(n-1)])
	}
	return out
}

// MagnetLink is a magnet for the torrent, with its name.
func (m Metainfo) MagnetLink() string {
	return "magnet:?xt=urn:btih:" + m.InfoHash + "&dn=" + strings.ReplaceAll(m.Name, " ", "+")
}

// A minimal bencode decoder: integers, byte strings, lists and dictionaries. Dictionaries keep
// where they start and end in the input, which the info hash needs.
type (
	blist []any
	bdict struct {
		m          map[string]any
		start, end int
	}
)

type bdecoder struct {
	data  []byte
	pos   int
	depth int
}

// maxBencodeDepth bounds the nesting a hostile file could use to exhaust the stack.
const maxBencodeDepth = 64

func (d *bdecoder) value() (any, error) {
	if d.pos >= len(d.data) {
		return nil, io.ErrUnexpectedEOF
	}
	d.depth++
	defer func() { d.depth-- }()
	if d.depth > maxBencodeDepth {
		return nil, errors.New("nested too deep")
	}
	switch c := d.data[d.pos]; {
	case c == 'i':
		end := bytes.IndexByte(d.data[d.pos:], 'e')
		if end < 0 {
			return nil, io.ErrUnexpectedEOF
		}
		n, err := strconv.ParseInt(string(d.data[d.pos+1:d.pos+end]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("bad integer at %d", d.pos)
		}
		d.pos += end + 1
		return n, nil
	case c == 'l':
		d.pos++
		var out blist
		for {
			if d.pos >= len(d.data) {
				return nil, io.ErrUnexpectedEOF
			}
			if d.data[d.pos] == 'e' {
				d.pos++
				return out, nil
			}
			v, err := d.value()
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
	case c == 'd':
		start := d.pos
		d.pos++
		out := bdict{m: map[string]any{}, start: start}
		for {
			if d.pos >= len(d.data) {
				return nil, io.ErrUnexpectedEOF
			}
			if d.data[d.pos] == 'e' {
				d.pos++
				out.end = d.pos
				return out, nil
			}
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			v, err := d.value()
			if err != nil {
				return nil, err
			}
			out.m[k] = v
		}
	case c >= '0' && c <= '9':
		return d.str()
	default:
		return nil, fmt.Errorf("unexpected byte %q at %d", c, d.pos)
	}
}

func (d *bdecoder) str() (string, error) {
	colon := bytes.IndexByte(d.data[d.pos:], ':')
	if colon < 0 {
		return "", io.ErrUnexpectedEOF
	}
	n, err := strconv.Atoi(string(d.data[d.pos : d.pos+colon]))
	if err != nil || n < 0 {
		return "", fmt.Errorf("bad string length at %d", d.pos)
	}
	start := d.pos + colon + 1
	if n > len(d.data)-start {
		return "", io.ErrUnexpectedEOF
	}
	d.pos = start + n
	return string(d.data[start:d.pos]), nil
}
