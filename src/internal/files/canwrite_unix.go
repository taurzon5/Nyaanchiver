//go:build !windows

package files

import "golang.org/x/sys/unix"

// CanWriteDir asks the system whether the daemon may create files in dir, writing nothing
// (decisions/224, decisions/225): access(2) with W_OK and X_OK, which also says no on a read-only
// mount.
func CanWriteDir(dir string) bool {
	return unix.Access(dir, unix.W_OK|unix.X_OK) == nil
}
