//go:build !windows

package api

import "golang.org/x/sys/unix"

// dirWritable asks the system whether the daemon may create files in dir, writing nothing: listing
// a folder must not leave probe files in every folder the picker passes through (decisions/224).
// Saving the folder still probes for real (files.ProbeWritable).
func dirWritable(dir string) bool {
	return unix.Access(dir, unix.W_OK|unix.X_OK) == nil
}
