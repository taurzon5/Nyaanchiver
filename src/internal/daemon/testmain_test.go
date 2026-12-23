package daemon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/taurzon5/Nyaanchiver/src/internal/kitsu"
)

// testLibrary is the library path of the tests whose helpers have no *testing.T. It lives under the
// package's scratch folder, never in /tmp's root or the real home.
var testLibrary string

// TestMain points HOME at a scratch folder for the whole package: files.DefaultConfig puts the
// library at ~/Animes, and a test that reaches the library gate or a config save would create that
// folder in the real home. The folder is removed when the package's tests end.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "nyaanchiver-daemon-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", root)
	os.Setenv("USERPROFILE", root) // os.UserHomeDir on Windows
	testLibrary = filepath.Join(root, "completed")
	// No test reaches Kitsu: the book scans' details lookup answers nothing unless a test stubs it.
	bookDetailsSearch = func(string) ([]kitsu.Manga, error) { return nil, errors.New("kitsu: no network in tests") }
	bookDetailsByID = func(int) (*kitsu.Manga, error) { return nil, errors.New("kitsu: no network in tests") }
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}
