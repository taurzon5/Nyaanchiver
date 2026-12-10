package unit

// The built-in updater's installed half (decisions/280, decisions/281): the release zip's Makefile
// installs nyaanchiver-update.path, nyaanchiver-update.service and the nyaanchiver-update runner,
// root's for install-system and the user's for install-user; and the runner reads the request as
// the service user without following a symlink, takes only a newer vX.Y.Z[-rc.N], and runs that
// tag's install.sh. Every system command (systemctl, runuser, curl, getent) is a stub that logs.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type updaterHarness struct {
	t     *testing.T
	root  string
	stubs string
	log   string
	pkg   string // the extracted zip: infra/linux plus fake binaries
	tmp   string
}

func newUpdaterHarness(t *testing.T) *updaterHarness {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the updater is Linux only")
	}
	for _, bin := range []string{"bash", "make", "dd"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available", bin)
		}
	}
	h := &updaterHarness{t: t, root: repoRoot(t), stubs: t.TempDir(), tmp: t.TempDir()}
	h.log = filepath.Join(h.tmp, "calls.log")
	h.pkg = filepath.Join(h.tmp, "Nyaanchiver_Linux_x86_v0.3.0")
	if err := os.MkdirAll(h.pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(h.root, "infra/linux"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(h.root, "infra/linux", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		h.write(filepath.Join(h.pkg, e.Name()), string(data), 0o644)
	}
	h.write(filepath.Join(h.pkg, "nyaanchiver-daemon"), "#!/bin/sh\necho 0.3.0\n", 0o755)
	h.write(filepath.Join(h.pkg, "nyaanchiver"), "#!/bin/sh\necho 'nyaanchiver version 0.3.0'\n", 0o755)
	h.write(filepath.Join(h.pkg, "icon.png"), "", 0o644)

	stub := func(name, body string) { h.write(filepath.Join(h.stubs, name), "#!/usr/bin/env bash\n"+body, 0o755) }
	stub("id", `
if [ "$#" = 1 ] && [ "$1" = -u ]; then echo "${STUB_UID:-0}"; exit 0; fi
if [ "$1" = -u ] && [ "$2" = svc ]; then echo 999; exit 0; fi
if [ "$1" = -gn ] && [ "$2" = svc ]; then echo svc; exit 0; fi
exec /usr/bin/id "$@"`)
	stub("systemctl", `echo "systemctl $*" >>"$STUB_LOG"`)
	stub("getent", `[ "$1" = passwd ] && [ "$2" = svc ] && echo "svc:x:999:999::$STUB_SVC_HOME:/usr/sbin/nologin"`)
	stub("useradd", `echo "useradd $*" >>"$STUB_LOG"`)
	// runuser -u USER -- cmd: logs who it ran as, then runs it (as the test's user).
	stub("runuser", `echo "runuser $2: ${*:4}" >>"$STUB_LOG"; shift 3; exec "$@"`)
	// curl -o FILE URL: an install.sh that logs its arguments and exits STUB_INSTALL_EXIT.
	stub("curl", `
out=""; url=""
while [ $# -gt 0 ]; do case "$1" in -o) out="$2"; shift ;; -*) ;; *) url="$1" ;; esac; shift; done
echo "curl $url" >>"$STUB_LOG"
[ -z "${STUB_CURL_FAIL:-}" ] || exit 22
printf '%s\n' 'echo "install.sh $* SERVICE_USER=${SERVICE_USER:-}" >>"$STUB_LOG"' 'echo "Components: app updated"' 'exit ${STUB_INSTALL_EXIT:-0}' >"$out"`)
	return h
}

func (h *updaterHarness) write(path, body string, mode os.FileMode) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		h.t.Fatal(err)
	}
}

func (h *updaterHarness) read(path string) string {
	h.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		h.t.Fatalf("%s: %v", path, err)
	}
	return string(data)
}

func (h *updaterHarness) cmd(env []string, name string, args ...string) (string, error) {
	h.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(),
		"PATH="+h.stubs+":"+os.Getenv("PATH"),
		"STUB_LOG="+h.log,
		"STUB_SVC_HOME="+filepath.Join(h.tmp, "svc-home"),
		"TMPDIR="+h.tmp,
	)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (h *updaterHarness) calls() string {
	data, _ := os.ReadFile(h.log)
	return string(data)
}

func TestZipMakefileInstallsTheUpdaterAsRootForASystemInstall(t *testing.T) {
	h := newUpdaterHarness(t)
	bin, units, results := filepath.Join(h.tmp, "bin"), filepath.Join(h.tmp, "systemd"), filepath.Join(h.tmp, "var-update")
	if err := os.MkdirAll(units, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := h.cmd(nil, "make", "--no-print-directory", "-C", h.pkg, "install-system",
		"SERVICE_USER=svc", "GLOBAL_INSTALL_DIR="+bin, "SYSTEM_SERVICE_DIR="+units, "UPDATE_RESULT_DIR="+results)
	if err != nil {
		t.Fatalf("make install-system: %v\n%s", err, out)
	}
	request := filepath.Join(h.tmp, "svc-home", ".nyaanchiver", "update-request")

	path := h.read(filepath.Join(units, "nyaanchiver-update.path"))
	if !strings.Contains(path, "PathExists="+request+"\n") || !strings.Contains(path, "WantedBy=multi-user.target") {
		t.Errorf("system path unit:\n%s", path)
	}
	service := h.read(filepath.Join(units, "nyaanchiver-update.service"))
	for _, want := range []string{
		`ExecStart="` + bin + `/nyaanchiver-update" --mode system --service-user "svc"`,
		`--request "` + request + `"`,
		`--result "` + results + `/update-result"`,
		`--daemon "` + bin + `/nyaanchiver-daemon"`,
		"Type=oneshot",
	} {
		if !strings.Contains(service, want) {
			t.Errorf("system update service lacks %q:\n%s", want, service)
		}
	}
	// Root: no User= line. The app's own service runs as svc.
	if strings.Contains(service, "\nUser=") || strings.Contains(service, "[Install]") {
		t.Errorf("the update service must run as root and only from the path unit:\n%s", service)
	}
	if app := h.read(filepath.Join(units, "nyaanchiver.service")); !strings.Contains(app, "User=svc") {
		t.Errorf("the app's service:\n%s", app)
	}
	for _, unit := range []string{path, service} {
		if strings.Contains(unit, "@") {
			t.Errorf("a placeholder was left:\n%s", unit)
		}
	}
	if fi, err := os.Stat(filepath.Join(bin, "nyaanchiver-update")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("runner: %v %v", fi, err)
	}
	if fi, err := os.Stat(results); err != nil || !fi.IsDir() {
		t.Errorf("result folder: %v", err)
	}
	if calls := h.calls(); !strings.Contains(calls, "systemctl enable --now nyaanchiver-update.path") ||
		strings.Contains(calls, "nyaanchiver-update.service") {
		t.Errorf("the path unit must be enabled, the service never started or restarted by make:\n%s", calls)
	}
}

func TestZipMakefileInstallsTheUpdaterAsTheUserForAUserInstall(t *testing.T) {
	h := newUpdaterHarness(t)
	home := filepath.Join(h.tmp, "home")
	out, err := h.cmd([]string{"HOME=" + home, "STUB_UID=1000", "SUDO_USER="}, "make", "--no-print-directory", "-C", h.pkg, "install-user", "HOME="+home)
	if err != nil {
		t.Fatalf("make install-user: %v\n%s", err, out)
	}
	units := filepath.Join(home, ".config/systemd/user")
	request := filepath.Join(home, ".nyaanchiver/update-request")
	path := h.read(filepath.Join(units, "nyaanchiver-update.path"))
	if !strings.Contains(path, "PathExists="+request+"\n") || !strings.Contains(path, "WantedBy=default.target") {
		t.Errorf("user path unit:\n%s", path)
	}
	service := h.read(filepath.Join(units, "nyaanchiver-update.service"))
	for _, want := range []string{
		`ExecStart="` + home + `/.local/bin/nyaanchiver-update" --mode user --request "` + request + `"`,
		`--result "` + home + `/.nyaanchiver/update-result"`,
	} {
		if !strings.Contains(service, want) {
			t.Errorf("user update service lacks %q:\n%s", want, service)
		}
	}
	if strings.Contains(service, "--service-user") || strings.Contains(service, "User=") || strings.Contains(service, "@") {
		t.Errorf("user update service:\n%s", service)
	}
	if !strings.Contains(h.calls(), "systemctl --user enable --now nyaanchiver-update.path") {
		t.Errorf("the user path unit was not enabled:\n%s", h.calls())
	}

	// install-global has no updater: it takes away the one install-user left.
	if out, err := h.cmd([]string{"HOME=" + home, "STUB_UID=0", "SUDO_USER="}, "make", "--no-print-directory", "-C", h.pkg, "install-global",
		"HOME="+home, "GLOBAL_INSTALL_DIR="+filepath.Join(h.tmp, "global")); err != nil {
		t.Fatalf("make install-global: %v\n%s", err, out)
	}
	for _, f := range []string{"nyaanchiver-update.path", "nyaanchiver-update.service"} {
		if _, err := os.Stat(filepath.Join(units, f)); err == nil {
			t.Errorf("install-global left %s", f)
		}
	}
}

// runner runs the zip's runner on a request with the given content and returns the result file.
func (h *updaterHarness) runner(mode string, env []string, request func(path string)) (result string, out string, err error) {
	h.t.Helper()
	data := filepath.Join(h.tmp, "data-"+mode)
	if err := os.MkdirAll(data, 0o755); err != nil {
		h.t.Fatal(err)
	}
	req := filepath.Join(data, "update-request")
	resultPath := filepath.Join(h.tmp, "result-"+mode, "update-result")
	os.Remove(resultPath)
	os.Remove(h.log)
	if request != nil {
		request(req)
	}
	daemon := filepath.Join(h.tmp, "daemon-"+mode)
	h.write(daemon, "#!/bin/sh\necho \"${STUB_INSTALLED:-0.2.2}\"\n", 0o755)
	args := []string{filepath.Join(h.pkg, "nyaanchiver-update.sh"), "--mode", mode, "--request", req, "--result", resultPath, "--daemon", daemon}
	if mode == "system" {
		args = append(args, "--service-user", "svc")
	}
	out, err = h.cmd(env, "bash", args...)
	result, _ = func() (string, error) { b, e := os.ReadFile(resultPath); return string(b), e }()
	if _, statErr := os.Lstat(req); statErr == nil {
		h.t.Errorf("the request is still there after the runner")
	}
	return result, out, err
}

func tagRequest(tag string) func(string) {
	return func(path string) {
		if err := os.WriteFile(path, []byte(tag), 0o600); err != nil {
			panic(err)
		}
	}
}

func TestUpdateRunnerInstallsANewerTagWithItsOwnInstallSh(t *testing.T) {
	h := newUpdaterHarness(t)
	result, out, err := h.runner("system", nil, tagRequest("v0.3.0\n"))
	if err != nil {
		t.Fatalf("runner: %v\n%s", err, out)
	}
	calls := h.calls()
	for _, want := range []string{
		"runuser svc: dd if=",    // read as the service user
		"iflag=nofollow",         // never through a symlink
		"runuser svc: rm -f -- ", // removed as the service user
		"curl https://raw.githubusercontent.com/taurzon5/Nyaanchiver/v0.3.0/install.sh", // that tag's, this repo's
		"install.sh --system --version v0.3.0 SERVICE_USER=svc",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls lack %q:\n%s", want, calls)
		}
	}
	if !strings.HasPrefix(result, "tag=v0.3.0\nstatus=done\n") || !strings.Contains(result, "exit_code=0\n") ||
		!strings.Contains(result, "\n\n") || !strings.Contains(result, "Components: app updated") {
		t.Errorf("result:\n%s", result)
	}

	// A user install: no runuser, no --system, the rc after the rc.
	result, out, err = h.runner("user", []string{"STUB_UID=1000", "STUB_INSTALLED=0.2.2-rc.1"}, tagRequest("v0.2.2-rc.2"))
	if err != nil {
		t.Fatalf("user runner: %v\n%s", err, out)
	}
	if calls := h.calls(); strings.Contains(calls, "runuser") || !strings.Contains(calls, "install.sh --version v0.2.2-rc.2 SERVICE_USER=\n") {
		t.Errorf("user calls:\n%s", calls)
	}
	if !strings.Contains(result, "status=done") {
		t.Errorf("user result:\n%s", result)
	}
}

func TestUpdateRunnerRefusesWhatIsNotANewerTag(t *testing.T) {
	h := newUpdaterHarness(t)
	cases := []struct {
		name, installed, request, message string
	}{
		{"the same version", "0.3.0", "v0.3.0", "not newer"},
		{"a downgrade", "0.3.0", "v0.2.9", "not newer"},
		{"an older rc", "0.3.0-rc.2", "v0.3.0-rc.1", "not newer"},
		{"an rc of the installed release", "0.3.0", "v0.3.0-rc.9", "not newer"},
		{"an unknown installed version", "dev", "v0.3.0", "not newer"},
		{"a branch", "0.2.2", "master", "did not hold a release tag"},
		{"a command", "0.2.2", "v0.3.0;reboot", "did not hold a release tag"},
		{"no v", "0.2.2", "0.3.0", "did not hold a release tag"},
		{"empty", "0.2.2", "", "did not hold a release tag"},
	}
	for _, c := range cases {
		result, out, err := h.runner("system", []string{"STUB_INSTALLED=" + c.installed}, tagRequest(c.request))
		if err == nil {
			t.Errorf("%s: the runner succeeded:\n%s", c.name, out)
		}
		if !strings.Contains(result, "status=failed") || !strings.Contains(result, c.message) {
			t.Errorf("%s: result:\n%s", c.name, result)
		}
		if strings.Contains(h.calls(), "curl") {
			t.Errorf("%s: install.sh was fetched", c.name)
		}
	}
}

func TestUpdateRunnerNeverFollowsASymlinkedRequest(t *testing.T) {
	h := newUpdaterHarness(t)
	secret := filepath.Join(h.tmp, "root-only")
	h.write(secret, "v9.9.9\n", 0o644)
	result, _, err := h.runner("system", nil, func(path string) {
		if err := os.Symlink(secret, path); err != nil {
			t.Fatal(err)
		}
	})
	if err == nil || !strings.Contains(result, "did not hold a release tag") {
		t.Errorf("a symlinked request was followed: err %v, result:\n%s", err, result)
	}
	if strings.Contains(result, "v9.9.9") || strings.Contains(h.calls(), "curl") {
		t.Errorf("the symlink's target reached the result or the install:\n%s\n%s", result, h.calls())
	}
	if h.read(secret) != "v9.9.9\n" {
		t.Error("the symlink's target was touched")
	}
}

func TestUpdateRunnerReportsAFailedInstallAndStartsTheAppAgain(t *testing.T) {
	h := newUpdaterHarness(t)
	result, _, err := h.runner("system", []string{"STUB_INSTALL_EXIT=3"}, tagRequest("v0.3.0"))
	if err == nil {
		t.Error("a failed install.sh must fail the runner")
	}
	if !strings.Contains(result, "status=failed") || !strings.Contains(result, "exit_code=3") || !strings.Contains(result, "Components: app updated") {
		t.Errorf("result:\n%s", result)
	}
	if !strings.Contains(h.calls(), "systemctl start nyaanchiver.service") {
		t.Errorf("the app was not started again:\n%s", h.calls())
	}

	result, _, _ = h.runner("user", []string{"STUB_UID=1000", "STUB_CURL_FAIL=1"}, tagRequest("v0.3.0"))
	if !strings.Contains(result, "status=failed") || !strings.Contains(h.calls(), "systemctl --user start nyaanchiver.service") {
		t.Errorf("a failed download: result:\n%s\ncalls:\n%s", result, h.calls())
	}
}

func TestUpdateRunnerWithoutARequestDoesNothing(t *testing.T) {
	h := newUpdaterHarness(t)
	result, out, err := h.runner("system", nil, nil)
	if calls := h.calls(); err != nil || result != "" || strings.Contains(calls, "curl") || strings.Contains(calls, "dd ") {
		t.Errorf("err %v, result %q, calls %q, out %q", err, result, calls, out)
	}
}
