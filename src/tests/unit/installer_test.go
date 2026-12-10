package unit

// install.sh and install-lxc.sh run against stubs (curl, dpkg-query, apt-get, systemctl, id): an
// update refreshes only the components that are installed, each once, and ends with one line per
// component (decisions/283). Nothing here touches the machine: every system command is a stub that
// writes what it was asked into a log.

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const fakeDeb = "fake kasmvnc deb"

// installerHarness is a scratch machine for the installers: a stub bin folder first on PATH, a
// fake dpkg database (one file per installed package, holding its version) and a fake release.
type installerHarness struct {
	t      *testing.T
	root   string
	dir    string // the stubs
	dpkg   string // <package> -> version
	log    string
	home   string
	env    []string
	osName string
}

func newInstallerHarness(t *testing.T) *installerHarness {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the installers are Linux scripts")
	}
	for _, bin := range []string{"bash", "unzip", "sha256sum", "make", "timeout"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available", bin)
		}
	}
	h := &installerHarness{t: t, root: repoRoot(t), dir: t.TempDir()}
	scratch := t.TempDir()
	h.dpkg = filepath.Join(scratch, "dpkg")
	h.log = filepath.Join(scratch, "calls.log")
	h.home = filepath.Join(scratch, "home")
	for _, d := range []string{h.dpkg, h.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	release := filepath.Join(scratch, "release")
	h.writeRelease(release)
	h.osName, _ = osRelease()

	stub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(h.dir, name), []byte("#!/usr/bin/env bash\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stub("uname", `case "$1" in -s) echo Linux ;; -m) echo x86_64 ;; *) /usr/bin/uname "$@" ;; esac`)
	stub("id", `if [ "$#" = 1 ] && [ "$1" = -u ]; then echo "${STUB_UID:-0}"; else exec /usr/bin/id "$@"; fi`)
	stub("dpkg", `echo amd64`)
	stub("dpkg-query", `
fmt=""; pkg=""
for a in "$@"; do case "$a" in -f=*) fmt="${a#-f=}" ;; -W) ;; *) pkg="$a" ;; esac; done
[ -f "$STUB_DPKG/$pkg" ] || exit 1
case "$fmt" in *Status*) printf 'install ok installed' ;; *) printf '%s' "$(cat "$STUB_DPKG/$pkg")" ;; esac`)
	stub("apt-get", `
echo "apt-get $*" >>"$STUB_LOG"
case " $* " in
*" --only-upgrade "*) [ -z "${STUB_QBIT_NEW:-}" ] || echo "$STUB_QBIT_NEW" >"$STUB_DPKG/qbittorrent-nox" ;;
*" firefox-esr "*) for p in firefox-esr matchbox-window-manager bubblewrap fonts-noto-cjk; do echo "${STUB_BROWSER_NEW:-1}" >"$STUB_DPKG/$p"; done ;;
*".deb "*) echo 1.4.0 >"$STUB_DPKG/kasmvncserver" ;;
esac
exit 0`)
	stub("apt-cache", `echo "  Candidate: (none)"`)
	stub("systemctl", `
echo "systemctl $*" >>"$STUB_LOG"
if [ "$1" = is-enabled ]; then [ "${STUB_QBIT_UNIT:-0}" = 1 ] && [[ "$*" == *"qbittorrent-nox@nyaanchiver.service"* ]]; exit; fi
exit 0`)
	stub("getent", `if [ "$1" = passwd ]; then echo "$2:x:999:999::$STUB_HOME:/usr/sbin/nologin"; else exit 2; fi`)
	stub("usermod", `echo "usermod $*" >>"$STUB_LOG"`)
	stub("runuser", `shift 2; [ "$1" = -- ] && shift; exec "$@"`)
	stub("hostname", `echo 192.0.2.10`)
	stub("curl", fmt.Sprintf(`
out=""; url=""
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift ;; -*) ;; *) url="$1" ;; esac; shift; done
echo "curl $url" >>"$STUB_LOG"
emit() { if [ -n "$out" ]; then cat >"$out"; else cat; fi; }
case "$url" in
*api.github.com/repos/taurzon5/Nyaanchiver/releases*)
	echo '{"tag_name":"v0.3.0","assets":[{"browser_download_url":"https://github.com/taurzon5/Nyaanchiver/releases/download/v0.3.0/Nyaanchiver_Linux_x86_v0.3.0.zip"}]}' ;;
*.zip) emit <%[1]q ;;
*.zip.sha256) emit <%[2]q ;;
*api.github.com/repos/kasmtech/KasmVNC/releases/latest)
	[ -z "${STUB_KASM_FAIL:-}" ] || exit 22
	n="kasmvncserver_debian_${STUB_CODENAME}_1.4.0_amd64.deb"
	printf '{"assets":[{"name":"%%s","uploader":{"login":"x"},"digest":"sha256:%%s","browser_download_url":"https://example.invalid/%%s"}]}\n' "$n" "$STUB_KASM_SUM" "$n" ;;
*.deb) printf %%s %[3]q | emit ;;
*) exit 22 ;;
esac`, filepath.Join(release, "Nyaanchiver_Linux_x86_v0.3.0.zip"), filepath.Join(release, "Nyaanchiver_Linux_x86_v0.3.0.zip.sha256"), fakeDeb))

	_, codename := osRelease()
	h.env = append(os.Environ(),
		"PATH="+h.dir+":"+os.Getenv("PATH"),
		"HOME="+h.home,
		"TMPDIR="+scratch,
		// Not left to the machine's accounts: one from before the rename would change the unit's name.
		"SERVICE_USER=nyaanchiver",
		"STUB_DPKG="+h.dpkg,
		"STUB_LOG="+h.log,
		"STUB_HOME="+filepath.Join(scratch, "service-home"),
		"STUB_CODENAME="+codename,
		fmt.Sprintf("STUB_KASM_SUM=%x", sha256.Sum256([]byte(fakeDeb))),
	)
	return h
}

// writeRelease builds the release zip a run downloads: a Makefile whose targets only log, and the
// system service file install.sh looks for.
func (h *installerHarness) writeRelease(dir string) {
	h.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		h.t.Fatal(err)
	}
	name := "Nyaanchiver_Linux_x86_v0.3.0"
	zipPath := filepath.Join(dir, name+".zip")
	f, err := os.Create(zipPath)
	if err != nil {
		h.t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for file, body := range map[string]string{
		"Makefile":                   "install-system install-user:\n\t@echo \"make $@\" >>\"$$STUB_LOG\"\n",
		"nyaanchiver-system.service": "[Service]\n",
	} {
		w, err := zw.Create(name + "/" + file)
		if err != nil {
			h.t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			h.t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		h.t.Fatal(err)
	}
	f.Close()
	data, err := os.ReadFile(zipPath)
	if err != nil {
		h.t.Fatal(err)
	}
	sum := fmt.Sprintf("%x  %s.zip\n", sha256.Sum256(data), name)
	if err := os.WriteFile(zipPath+".sha256", []byte(sum), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func osRelease() (id, codename string) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, value, _ := strings.Cut(line, "=")
		value = strings.Trim(value, `"`)
		switch key {
		case "ID":
			id = value
		case "VERSION_CODENAME":
			codename = value
		}
	}
	return id, codename
}

func (h *installerHarness) installed(pkg, version string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dpkg, pkg), []byte(version+"\n"), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// run runs a script of the repo with the stubs and extra env; it returns the output, the calls the
// stubs logged and the exit error.
func (h *installerHarness) run(script string, env []string, args ...string) (string, string, error) {
	h.t.Helper()
	_ = os.Remove(h.log)
	cmd := exec.Command("bash", append([]string{filepath.Join(h.root, script)}, args...)...)
	cmd.Env = append(append([]string{}, h.env...), env...)
	cmd.Dir = h.home
	out, err := cmd.CombinedOutput()
	calls, _ := os.ReadFile(h.log)
	return string(out), string(calls), err
}

func countLines(calls, prefix string) int {
	n := 0
	for _, line := range strings.Split(calls, "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

func TestInstallerUpdatesInstalledBrowserAndInstallersQBittorrentOnce(t *testing.T) {
	h := newInstallerHarness(t)
	if h.osName != "debian" {
		t.Skip("install_browser reads /etc/os-release and supports Debian only")
	}
	for _, p := range []string{"firefox-esr", "matchbox-window-manager", "bubblewrap", "fonts-noto-cjk"} {
		h.installed(p, "0")
	}
	h.installed("kasmvncserver", "1.3.0")
	h.installed("qbittorrent-nox", "5.0.0-1")

	out, calls, err := h.run("install.sh", []string{"STUB_QBIT_UNIT=1", "STUB_QBIT_NEW=5.1.0-1"}, "--system")
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	if n := countLines(calls, "apt-get update"); n != 1 {
		t.Errorf("apt-get update ran %d times, want once:\n%s", n, calls)
	}
	if n := countLines(calls, "apt-get install -y -q --only-upgrade"); n != 1 {
		t.Errorf("qBittorrent's package upgraded %d times, want once:\n%s", n, calls)
	}
	if !strings.Contains(calls, "systemctl try-restart qbittorrent-nox@nyaanchiver.service") {
		t.Errorf("the changed qBittorrent was not restarted:\n%s", calls)
	}
	for _, want := range []string{
		"in-app browser:  updated (",
		"kasmvncserver 1.3.0 -> 1.4.0",
		"qBittorrent:     updated 5.0.0-1 -> 5.1.0-1, qbittorrent-nox@nyaanchiver.service restarted",
		"app:             ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Its settings are never the installer's to touch on an update.
	if strings.Contains(calls, "config set") || strings.Contains(calls, "qbittorrent-nox@nyaanchiver.service restart") {
		t.Errorf("the update touched qBittorrent's setup:\n%s", calls)
	}
}

func TestInstallerUpdateFailureOfAComponentIsAWarning(t *testing.T) {
	h := newInstallerHarness(t)
	h.installed("kasmvncserver", "1.3.0")
	h.installed("qbittorrent-nox", "5.0.0-1")

	out, calls, err := h.run("install.sh", []string{"STUB_QBIT_UNIT=1", "STUB_KASM_FAIL=1"}, "--system")
	if err != nil {
		t.Fatalf("a failed browser update must not fail the app's install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"warning: the in-app browser was not updated",
		"in-app browser:  update failed",
		"qBittorrent:     unchanged (5.0.0-1)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(calls, "try-restart qbittorrent") {
		t.Errorf("an unchanged qBittorrent was restarted:\n%s", calls)
	}
}

func TestInstallerInstallsNothingThatIsNotThere(t *testing.T) {
	h := newInstallerHarness(t)
	// A qBittorrent the user installed and runs on their own: no qbittorrent-nox@ unit enabled.
	h.installed("qbittorrent-nox", "5.0.0-1")

	out, calls, err := h.run("install.sh", nil, "--system")
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	if strings.Contains(calls, "apt-get") {
		t.Errorf("apt ran with nothing installed to update:\n%s", calls)
	}
	for _, want := range []string{
		"in-app browser:  not installed (skipped)",
		"qBittorrent:     installed but not set up by install-lxc.sh (left alone)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestInstallerWithoutFlagsLeaveInstalledComponents(t *testing.T) {
	h := newInstallerHarness(t)
	h.installed("kasmvncserver", "1.3.0")
	h.installed("qbittorrent-nox", "5.0.0-1")

	out, calls, err := h.run("install.sh", []string{"STUB_QBIT_UNIT=1"}, "--system", "--without-browser", "--without-qbittorrent")
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	if strings.Contains(calls, "apt-get") {
		t.Errorf("apt ran despite --without-browser --without-qbittorrent:\n%s", calls)
	}
	for _, want := range []string{
		"in-app browser:  installed, not updated (--without-browser)",
		"qBittorrent:     installed, not touched here (--without-qbittorrent)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, _, err := h.run("install.sh", nil, "--with-browser", "--without-browser"); err == nil {
		t.Error("--with-browser with --without-browser must be refused")
	}
}

func TestInstallerAsUserSaysHowToUpdateWhatNeedsRoot(t *testing.T) {
	h := newInstallerHarness(t)
	h.installed("kasmvncserver", "1.3.0")
	cli := filepath.Join(h.home, ".local/bin/nyaanchiver")
	if err := os.MkdirAll(filepath.Dir(cli), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cli, []byte("#!/bin/sh\necho 'nyaanchiver version 0.2.2'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, calls, err := h.run("install.sh", []string{"STUB_UID=1000"})
	if err != nil {
		t.Fatalf("install.sh failed: %v\n%s", err, out)
	}
	if strings.Contains(calls, "apt-get") {
		t.Errorf("a user install ran apt:\n%s", calls)
	}
	for _, want := range []string{
		"sudo bash -s -- --with-browser",
		"in-app browser:  installed, not updated: that needs root",
		"app:             updated v0.2.2 -> v0.3.0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// install-lxc.sh leaves the updates to install.sh, so each happens once, and with --qbittorrent it
// tells install.sh to keep off qBittorrent, which it then sets up itself.
func TestInstallLXCLeavesComponentUpdatesToInstallSh(t *testing.T) {
	h := newInstallerHarness(t)
	if h.osName != "debian" {
		t.Skip("install-lxc.sh supports Debian only")
	}
	h.installed("qbittorrent-nox", "5.0.0-1")

	out, calls, err := h.run("install-lxc.sh", []string{"STUB_QBIT_UNIT=1", "STUB_QBIT_NEW=5.1.0-1"})
	if err != nil {
		t.Fatalf("install-lxc.sh failed: %v\n%s", err, out)
	}
	if n := countLines(calls, "apt-get install -y -q --only-upgrade"); n != 1 {
		t.Errorf("qBittorrent's package upgraded %d times, want once:\n%s", n, calls)
	}
	for _, want := range []string{
		"qBittorrent:     updated 5.0.0-1 -> 5.1.0-1",
		"set up by an earlier --qbittorrent",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}

	// --qbittorrent: install.sh is told to keep off; the stub apt-cache then has no package, so the
	// setup stops right after install.sh, which is all this needs.
	out, calls, _ = h.run("install-lxc.sh", []string{"STUB_QBIT_UNIT=1", "STUB_QBIT_NEW=5.2.0-1"}, "--qbittorrent")
	if strings.Contains(calls, "--only-upgrade") {
		t.Errorf("install.sh upgraded qBittorrent although install-lxc.sh sets it up:\n%s", calls)
	}
	if !strings.Contains(out, "qBittorrent:     installed, not touched here (--without-qbittorrent)") {
		t.Errorf("install.sh was not told to keep off qBittorrent:\n%s", out)
	}
	if _, _, err := h.run("install-lxc.sh", nil, "--qbittorrent", "--without-qbittorrent"); err == nil {
		t.Error("--qbittorrent with --without-qbittorrent must be refused")
	}
}
