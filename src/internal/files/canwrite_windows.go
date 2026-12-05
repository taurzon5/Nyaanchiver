//go:build windows

package files

import "os"

// CanWriteDir on Windows: ACLs decide, and a folder's read-only attribute doesn't, so the answer is
// "it exists"; the probe file every reprobeEvery and on save is the real check (decisions/224,
// decisions/225).
func CanWriteDir(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}
