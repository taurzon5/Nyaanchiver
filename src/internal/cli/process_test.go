package cli

import (
	"github.com/taurzon5/Nyaanchiver/src/internal/instance"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

// startOtherProcess runs a process that is not the daemon, for a PID file to name, and reports on
// the returned channel when it ends.
func startOtherProcess(t *testing.T) (pid int, ended <-chan struct{}) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("starts a POSIX sleep")
	}
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Skipf("no sleep to start: %v", err)
	}
	done := make(chan struct{})
	go func() {
		_ = other.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = other.Process.Kill()
		<-done
	})
	return other.Process.Pid, done
}

func writePID(t *testing.T, dir string, pid int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, pidFileName), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A daemon that crashed leaves daemon.pid behind, and its number can belong to any process by now.
// The data folder's lock, free once the daemon ended, says so: stop signals nothing and the daemon
// reads as stopped (decisions/255).
func TestStopLeavesAloneTheProcessAStalePIDFileNames(t *testing.T) {
	dir := t.TempDir()
	pid, ended := startOtherProcess(t)
	writePID(t, dir, pid)
	release, err := instance.Lock(dir) // a daemon of this version ran here, and ended
	if err != nil {
		t.Fatal(err)
	}
	release()

	if running, err := isRunningWithPID(dir); running || err != nil {
		t.Errorf("isRunningWithPID = %v, %v; want not running", running, err)
	}
	if err := stopWithPID(dir); err == nil {
		t.Error("stop reported success on a stale PID file")
	}
	select {
	case <-ended:
		t.Fatal("stop killed the process a stale PID file named")
	case <-time.After(300 * time.Millisecond):
	}
}

// While a daemon holds the lock it is running; with no lock file at all (a daemon from before the
// lock) the PID file still decides, as it always did.
func TestIsRunningAsksTheLockThenThePIDFile(t *testing.T) {
	pid, _ := startOtherProcess(t)

	held := t.TempDir()
	writePID(t, held, pid)
	release, err := instance.Lock(held)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if running, err := isRunningWithPID(held); !running || err != nil {
		t.Errorf("lock held: isRunningWithPID = %v, %v; want running", running, err)
	}

	older := t.TempDir()
	writePID(t, older, pid)
	if running, err := isRunningWithPID(older); !running || err != nil {
		t.Errorf("no lock file, live pid: isRunningWithPID = %v, %v; want running", running, err)
	}
}
