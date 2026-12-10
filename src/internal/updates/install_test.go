package updates

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidTag(t *testing.T) {
	for _, tag := range []string{"v0.2.2", "v10.20.30", "v0.2.2-rc.1", "v1.0.0-rc.12"} {
		if !ValidTag(tag) {
			t.Errorf("ValidTag(%q) = false", tag)
		}
	}
	for _, tag := range []string{
		"", "0.2.2", "v0.2", "v0.2.2-beta", "v0.2.2-rc1", "v0.2.2 ", "master", "v0.2.2\n", "v0.2.2;rm -rf /",
		"../v0.2.2", "v0.2.2-rc.1-rc.2", "v" + strings.Repeat("9", 40) + ".0.0",
	} {
		if ValidTag(tag) {
			t.Errorf("ValidTag(%q) = true", tag)
		}
	}
	if TagOf("0.2.2") != "v0.2.2" || TagOf("v0.2.2") != "v0.2.2" || TagOf(" ") != "" {
		t.Error("TagOf does not put a single v in front")
	}
}

// scratchInstaller is an Installer whose system and user unit folders, Docker markers and result
// are in a temp folder.
func scratchInstaller(t *testing.T, version string) *Installer {
	t.Helper()
	root := t.TempDir()
	in := &Installer{
		DataDir:           filepath.Join(root, "data"),
		Version:           version,
		GOOS:              "linux",
		DockerMarkers:     []string{filepath.Join(root, ".dockerenv")},
		SystemUnitDir:     filepath.Join(root, "etc"),
		UserUnitDir:       filepath.Join(root, "user"),
		SystemServicePath: filepath.Join(root, "etc", "nyaanchiver.service"),
		UserServicePath:   filepath.Join(root, "user", "nyaanchiver.service"),
		SystemResult:      filepath.Join(root, "var", "update-result"),
	}
	for _, d := range []string{in.DataDir, in.SystemUnitDir, in.UserUnitDir, filepath.Dir(in.SystemResult)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return in
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func pathUnit(request string) string {
	return "[Unit]\nDescription=x\n\n[Path]\nPathExists=" + request + "\nUnit=nyaanchiver-update.service\n"
}

func TestSupportFindsTheUnitWatchingThisDaemonsRequest(t *testing.T) {
	in := scratchInstaller(t, "0.2.2")
	if s := in.Support(); s.CanUpdate() || s.WhyNot != WhyNoUpdater || !strings.Contains(s.WhyNotText, "install.sh") {
		t.Errorf("no unit: %+v", s)
	}

	// A unit watching another data folder (another user's, a dev daemon's) never sees this request.
	writeFile(t, filepath.Join(in.SystemUnitDir, PathUnitName), pathUnit("/var/lib/someone-else/.nyaanchiver/update-request"))
	if s := in.Support(); s.CanUpdate() {
		t.Errorf("a unit watching another folder was taken for this one: %+v", s)
	}

	writeFile(t, filepath.Join(in.UserUnitDir, PathUnitName), pathUnit(in.RequestPath()))
	if s := in.Support(); s.Mode != ModeUser {
		t.Errorf("user unit: %+v", s)
	}
	writeFile(t, filepath.Join(in.SystemUnitDir, PathUnitName), pathUnit(in.RequestPath()))
	if s := in.Support(); s.Mode != ModeSystem {
		t.Errorf("system unit: %+v", s)
	}
}

func TestSupportExplainsWhereItCannot(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(*Installer)
		why    string
		saying string
	}{
		{"dev build", func(i *Installer) { i.Version = "dev" }, WhyDevBuild, "source checkout"},
		{"windows", func(i *Installer) { i.GOOS = "windows" }, WhyWindows, ".exe"},
		{"macOS", func(i *Installer) { i.GOOS = "darwin" }, WhyOtherOS, "release"},
		{"docker", func(i *Installer) { writeFile(t, i.DockerMarkers[0], "") }, WhyDocker, "docker compose pull"},
		{"system service without updater", func(i *Installer) { writeFile(t, i.SystemServicePath, "") }, WhyNoUpdater, "sudo bash -s -- --system"},
		{"user service without updater", func(i *Installer) {
			writeFile(t, i.UserServicePath, "ExecStart=/home/u/.local/bin/nyaanchiver-daemon\n")
		}, WhyNoUpdater, "install.sh | bash"},
		// install-global's user unit runs /usr/local/bin's daemon: install.sh would add a second copy.
		{"install-global", func(i *Installer) { writeFile(t, i.UserServicePath, "ExecStart=/usr/local/bin/nyaanchiver-daemon\n") }, WhyNoUpdater, "uninstall-global"},
	}
	for _, c := range cases {
		in := scratchInstaller(t, "0.2.2")
		// Even with the unit there: Docker, Windows and a dev build never update this way.
		writeFile(t, filepath.Join(in.SystemUnitDir, PathUnitName), pathUnit(in.RequestPath()))
		if c.why == WhyNoUpdater {
			os.Remove(filepath.Join(in.SystemUnitDir, PathUnitName))
		}
		c.setup(in)
		s := in.Support()
		if s.CanUpdate() || s.WhyNot != c.why || !strings.Contains(s.WhyNotText, c.saying) {
			t.Errorf("%s: %+v, want %s saying %q", c.name, s, c.why, c.saying)
		}
	}
}

func TestRequestWritesTheTagWhole(t *testing.T) {
	in := scratchInstaller(t, "0.2.2")
	if err := in.Request("v0.3.0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(in.RequestPath())
	if err != nil || string(data) != "v0.3.0\n" {
		t.Errorf("request = %q, %v", data, err)
	}
	entries, _ := os.ReadDir(in.DataDir)
	if len(entries) != 1 {
		t.Errorf("the temporary file was left behind: %v", entries)
	}
	if st := in.Status(); st.State != StateRequested || st.Requested != "v0.3.0" || st.RequestedAt == nil {
		t.Errorf("status after a request: %+v", st)
	}

	for _, bad := range []string{"0.3.0", "master", "v0.3.0\nv0.0.1"} {
		if err := in.Request(bad); err == nil {
			t.Errorf("Request(%q) was accepted", bad)
		}
	}
}

func TestRequestIsRefusedWhileAnUpdateRuns(t *testing.T) {
	in := scratchInstaller(t, "0.2.2")
	writeFile(t, filepath.Join(in.DataDir, UserResultFileName),
		"tag=v0.3.0\nstatus=running\nstarted_at="+time.Now().UTC().Format(time.RFC3339)+"\nfinished_at=\nexit_code=\nmessage=installing\n\n")
	if err := in.Request("v0.3.0"); err != ErrUpdateRunning {
		t.Errorf("Request while running = %v", err)
	}
	if _, err := os.Stat(in.RequestPath()); err == nil {
		t.Error("a request was written while an update runs")
	}
}

func TestStatusReadsTheRunnersResult(t *testing.T) {
	in := scratchInstaller(t, "0.2.2")
	writeFile(t, filepath.Join(in.SystemUnitDir, PathUnitName), pathUnit(in.RequestPath()))
	if st := in.Status(); st.State != StateIdle || st.LastResult != nil {
		t.Errorf("nothing yet: %+v", st)
	}

	writeFile(t, in.SystemResult, "tag=v0.3.0\nstatus=done\nstarted_at=2026-12-09T10:00:00Z\nfinished_at=2026-12-09T10:02:00Z\nexit_code=0\nmessage=installed v0.3.0\n\nline one\nComponents:\n  app: updated\n")
	st := in.Status()
	r := st.LastResult
	if st.State != StateDone || r == nil || r.Tag != "v0.3.0" || r.ExitCode == nil || *r.ExitCode != 0 ||
		r.FinishedAt == nil || r.Message != "installed v0.3.0" || !strings.Contains(r.Output, "app: updated") {
		t.Errorf("done: %+v %+v", st, r)
	}

	// A user install's result is in the data folder, not root's.
	user := scratchInstaller(t, "0.2.2")
	writeFile(t, filepath.Join(user.UserUnitDir, PathUnitName), pathUnit(user.RequestPath()))
	writeFile(t, filepath.Join(user.DataDir, UserResultFileName), "tag=v0.3.0\nstatus=failed\nexit_code=1\nmessage=install.sh of v0.3.0 failed (exit 1)\n\nerror: x\n")
	if st := user.Status(); st.State != StateFailed || st.LastResult.Output != "error: x\n" {
		t.Errorf("user failed: %+v", st)
	}

	// Still "running" long after the runner's timeout: nothing will finish it.
	old := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	writeFile(t, in.SystemResult, "tag=v0.3.0\nstatus=running\nstarted_at="+old+"\nmessage=installing\n\n")
	if st := in.Status(); st.State != StateFailed || !strings.Contains(st.LastResult.Message, "journalctl") {
		t.Errorf("stale running: %+v", st)
	}
	recent := time.Now().UTC().Format(time.RFC3339)
	writeFile(t, in.SystemResult, "tag=v0.3.0\nstatus=running\nstarted_at="+recent+"\nmessage=installing\n\n")
	if st := in.Status(); st.State != StateRunning {
		t.Errorf("running: %+v", st)
	}
}

// The result's folder is root's; the request's is the service user's, and a symlink there is never
// followed when the daemon reads it back.
func TestStatusDoesNotFollowASymlinkedRequest(t *testing.T) {
	in := scratchInstaller(t, "0.2.2")
	secret := filepath.Join(t.TempDir(), "secret")
	writeFile(t, secret, "v9.9.9\n")
	if err := os.Symlink(secret, in.RequestPath()); err != nil {
		t.Fatal(err)
	}
	if st := in.Status(); st.State != StateRequested || st.Requested != "" {
		t.Errorf("a symlinked request was read through: %+v", st)
	}
}

func TestAutoRequestWaitsForTheCheckAndSkipsAFailedTag(t *testing.T) {
	autoWait = time.Millisecond
	t.Cleanup(func() { autoWait = 30 * time.Second })
	in := scratchInstaller(t, "0.2.2")
	writeFile(t, filepath.Join(in.SystemUnitDir, PathUnitName), pathUnit(in.RequestPath()))

	var busy atomic.Bool
	busy.Store(true)
	in.AutoRequest("v0.3.0", busy.Load)
	time.Sleep(20 * time.Millisecond)
	if _, err := os.Stat(in.RequestPath()); err == nil {
		t.Fatal("auto-update requested while a check was running")
	}
	busy.Store(false)
	waitFor(t, func() bool { _, err := os.Stat(in.RequestPath()); return err == nil })

	// That install failed: the same tag is not asked for again on its own, a newer one is.
	os.Remove(in.RequestPath())
	writeFile(t, in.SystemResult, "tag=v0.3.0\nstatus=failed\nexit_code=1\nmessage=failed\n\n")
	in.AutoRequest("v0.3.0", busy.Load)
	time.Sleep(20 * time.Millisecond)
	if _, err := os.Stat(in.RequestPath()); err == nil {
		t.Error("auto-update asked again for a tag whose install failed")
	}
	in.AutoRequest("v0.3.1", busy.Load)
	waitFor(t, func() bool { data, _ := os.ReadFile(in.RequestPath()); return string(data) == "v0.3.1\n" })

	// Never an older version, never without the updater.
	os.Remove(in.RequestPath())
	in.AutoRequest("v0.2.1", busy.Load)
	none := scratchInstaller(t, "0.2.2")
	none.AutoRequest("v0.3.0", busy.Load)
	time.Sleep(20 * time.Millisecond)
	if _, err := os.Stat(in.RequestPath()); err == nil {
		t.Error("auto-update asked for an older version")
	}
	if _, err := os.Stat(none.RequestPath()); err == nil {
		t.Error("auto-update asked with no updater installed")
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
