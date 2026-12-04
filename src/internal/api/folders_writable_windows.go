//go:build windows

package api

import "os"

// dirWritable on Windows: ACLs decide, and the read-only attribute on a folder doesn't, so the
// answer is "it exists"; saving the folder probes for real (files.ProbeWritable, decisions/224).
func dirWritable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}
