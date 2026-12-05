package main

import (
	"context"
	"github.com/taurzon5/Nyaanchiver/src/internal/env"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/datadir"
)

// systemServiceUnit is the unit `install.sh --system` (and so install-lxc.sh) installs.
const systemServiceUnit = "nyaanchiver.service"

// localDataDir is the data folder the commands that read files read (logs, report):
// NYAANCHIVER_DATA_DIR (or AAD_DATA_DIR) when set; else, for root on Linux with no daemon data of
// its own, the system service's, which belongs to its service user (/var/lib/nyaanchiver/.nyaanchiver
// by default); else the current user's. Without the middle step, root in an LXC read
// /root/.nyaanchiver and found no log. It never moves the folder from before the rename: an older
// daemon may still be using it (datadir.Find).
func localDataDir() (string, error) {
	if d := strings.TrimSpace(env.Get("DATA_DIR")); d != "" {
		return d, nil
	}
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		own := ""
		if home, err := os.UserHomeDir(); err == nil {
			own = datadir.In(home)
		}
		if !hasDaemonData(own) {
			if d := systemServiceDataDir(); hasDaemonData(d) {
				return d, nil
			}
		}
	}
	return datadir.Find()
}

// hasDaemonData says whether dir is a daemon's data folder: it has its config.json or its log.
func hasDaemonData(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"config.json", "daemon.log"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// systemServiceDataDir is the data folder of the system service's user, "" when there is no such
// service or it runs as root.
func systemServiceDataDir() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "User", "--value", systemServiceUnit).Output()
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(out))
	if name == "" || name == "root" {
		return ""
	}
	u, err := user.Lookup(name)
	if err != nil || u.HomeDir == "" {
		return ""
	}
	return datadir.In(u.HomeDir)
}
