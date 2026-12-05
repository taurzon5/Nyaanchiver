//go:build linux

package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/taurzon5/Nyaanchiver/src/internal/logger"
)

const supported = true

// displayGeometry is the display's size until the web client resizes it to its own.
const displayGeometry = "1600x900"

func setProcessGroup(cmd *exec.Cmd) {
	// Its own group, so a stop reaches Firefox's child processes too; killed with the app, so a
	// crashed app leaves no browser behind.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

func terminateGroup(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
func killGroup(cmd *exec.Cmd)      { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// x11SocketDir is where X servers put their sockets. A var for tests.
var x11SocketDir = "/tmp/.X11-unix"

// freeDisplay is the first display number from 20 with neither a socket nor a lock file.
func freeDisplay() int {
	for n := 20; n < 100; n++ {
		_, errSock := os.Stat(filepath.Join(x11SocketDir, "X"+strconv.Itoa(n)))
		_, errLock := os.Stat(fmt.Sprintf("/tmp/.X%d-lock", n))
		if os.IsNotExist(errSock) && os.IsNotExist(errLock) {
			return n
		}
	}
	return -1
}

// freePort asks the kernel for a free 127.0.0.1 port.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// launchInstance starts KasmVNC, the window manager and Firefox for one run of the browser.
func launchInstance(ctx context.Context, m *Manager, in install, s Settings) (*instance, error) {
	run := m.runDir()
	display := freeDisplay()
	if display < 0 {
		return nil, errors.New("no free X display number between 20 and 99")
	}
	xauth := filepath.Join(run, "Xauthority")
	if err := writeXauthority(xauth, display); err != nil {
		return nil, fmt.Errorf("writing the display's cookie: %w", err)
	}
	inst := &instance{display: display, startedAt: time.Now(), gpu: in.renderNode}

	port := s.LANPort
	if !s.LAN {
		p, err := freePort()
		if err != nil {
			return nil, fmt.Errorf("finding a free port for KasmVNC: %w", err)
		}
		port = p
	}
	inst.target.Port = port
	args := []string{":" + strconv.Itoa(display), "-auth", xauth, "-geometry", displayGeometry, "-depth", "24",
		"-websocketPort", strconv.Itoa(port), "-httpd", in.www, "-SecurityTypes", "None", "-AlwaysShared"}
	if s.LAN {
		args = append(args, "-interface", "0.0.0.0")
	} else {
		args = append(args, "-interface", "127.0.0.1")
	}

	// The password is the proxy's alone, against other local processes; the LAN switch needs the
	// user's own and TLS (decisions/187).
	if s.Access == AccessNone {
		args = append(args, "-DisableBasicAuth")
	} else {
		pass := s.Password
		if s.Access != AccessPassword || pass == "" {
			pass = randomToken(24)
		}
		file := filepath.Join(run, "kasmpasswd")
		if err := writeKasmPassword(in.passwd, file, pass); err != nil {
			return nil, err
		}
		args = append(args, "-KasmPasswordFile", file)
		inst.target.User, inst.target.Password = kasmUser, pass
	}

	if s.LAN {
		cert, key := filepath.Join(run, "cert.pem"), filepath.Join(run, "key.pem")
		if _, err := os.Stat(cert); err != nil {
			if err := writeSelfSignedCert(cert, key); err != nil {
				return nil, fmt.Errorf("making the LAN certificate: %w", err)
			}
		}
		args = append(args, "-cert", cert, "-key", key, "-sslOnly", "1")
		inst.target.TLS = true
	} else {
		args = append(args, "-sslOnly", "0")
	}
	if in.renderNode != "" {
		args = append(args, "-hw3d", "-drinode", in.renderNode)
	}

	xlog := openLog(filepath.Join(run, "kasmvnc.log"))
	xcmd := exec.Command(in.xvnc, args...)
	xcmd.Env = append(os.Environ(), "HOME="+m.homeDir())
	xcmd.Stdout, xcmd.Stderr = xlog, xlog
	xvnc, err := startProcess(xcmd)
	xlog.Close() // the child has its own copy
	if err != nil {
		return nil, fmt.Errorf("starting KasmVNC: %w", err)
	}
	inst.xvnc = xvnc
	if err := waitReady(ctx, xvnc, display, port); err != nil {
		inst.stop()
		return nil, fmt.Errorf("%w (see %s)", err, filepath.Join(run, "kasmvnc.log"))
	}

	env := displayEnv(display, xauth, m.homeDir())
	if in.wm != "" {
		wcmd := exec.Command(in.wm, "-use_titlebar", "no", "-use_cursor", "yes")
		wcmd.Env = env
		if inst.wm, err = startProcess(wcmd); err != nil {
			logger.Logger.Warn().Err(err).Msg("Browser: the window manager didn't start; Firefox won't fill the page")
		}
	}

	ffArgs := []string{in.firefox, "--no-remote", "--new-instance", "--profile", m.profileDir()}
	if !hasSession(m.profileDir()) {
		// "Restore the last session" with none to restore opens a blank tab, not the homepage.
		ffArgs = append(ffArgs, firstPage)
	}
	if note := sandboxProblem(in); note != "" {
		inst.sandboxNote = note
	} else {
		ffArgs = append(bwrapArgs(in, display, xauth, m.homeDir(), m.profileDir()), ffArgs...)
		inst.sandboxed = true
	}
	ffLog := filepath.Join(run, "firefox.log")
	startFirefox := func() (*process, error) {
		c := exec.Command(ffArgs[0], ffArgs[1:]...)
		c.Env = env
		f := openLog(ffLog)
		c.Stdout, c.Stderr = f, f
		defer f.Close()
		return startProcess(c)
	}
	if inst.firefox, err = startFirefox(); err != nil {
		inst.stop()
		return nil, fmt.Errorf("starting Firefox: %w", err)
	}

	go watchDisplay(m, inst)
	go watchFirefox(m, inst, startFirefox)
	return inst, nil
}

// writeKasmPassword writes KasmVNC's password file with kasmvncpasswd, the password on stdin
// (twice, as it asks). Write permission lets the viewer type and click.
func writeKasmPassword(passwd, file, pass string) error {
	_ = os.Remove(file)
	cmd := exec.Command(passwd, "-u", kasmUser, "-w", "-o", file)
	cmd.Stdin = strings.NewReader(pass + "\n" + pass + "\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("kasmvncpasswd: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Chmod(file, 0o600)
}

// openLog truncates a run log; a log that can't be opened goes nowhere.
func openLog(path string) *os.File {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		f, _ = os.Open(os.DevNull)
	}
	return f
}

// displayEnv is the environment of the X clients: the app's own, pointed at the display, with a
// desktop's Wayland session left out so Firefox draws on X.
func displayEnv(display int, xauth, home string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "DISPLAY", "XAUTHORITY", "HOME", "WAYLAND_DISPLAY", "MOZ_ENABLE_WAYLAND", "GDK_BACKEND":
			continue
		}
		env = append(env, kv)
	}
	return append(env, "DISPLAY=:"+strconv.Itoa(display), "XAUTHORITY="+xauth, "HOME="+home,
		"MOZ_ENABLE_WAYLAND=0", "GDK_BACKEND=x11", "MOZ_CRASHREPORTER_DISABLE=1")
}

// waitReady waits for the display's socket and KasmVNC's port.
func waitReady(ctx context.Context, p *process, display, port int) error {
	sock := filepath.Join(x11SocketDir, "X"+strconv.Itoa(display))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if p.exited() {
			return errors.New("KasmVNC exited while starting")
		}
		if _, err := os.Stat(sock); err == nil {
			if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Second); err == nil {
				c.Close()
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return errors.New("KasmVNC didn't come up within 10 seconds")
}

// watchDisplay stops the browser when KasmVNC exits on its own.
func watchDisplay(m *Manager, inst *instance) {
	<-inst.xvnc.done
	if !inst.isStopping() {
		m.exited(inst, "KasmVNC stopped on its own; see "+filepath.Join(m.runDir(), "kasmvnc.log"))
	}
}

// watchFirefox starts Firefox again when it closes (its last tab closed, a crash), so the page
// never shows an empty display; five closes within a minute stop the browser instead.
func watchFirefox(m *Manager, inst *instance, start func() (*process, error)) {
	var exits []time.Time
	for {
		inst.mu.Lock()
		ff := inst.firefox
		inst.mu.Unlock()
		<-ff.done
		if inst.isStopping() {
			return
		}
		inst.mu.Lock()
		rescaled := inst.rescaling
		inst.rescaling = false
		inst.mu.Unlock()
		now := time.Now()
		if !rescaled {
			exits = append(exits, now)
		}
		for len(exits) > 0 && now.Sub(exits[0]) > time.Minute {
			exits = exits[1:]
		}
		if len(exits) >= 5 {
			m.exited(inst, "Firefox closed five times within a minute; see "+filepath.Join(m.runDir(), "firefox.log"))
			return
		}
		time.Sleep(time.Second)
		if inst.isStopping() {
			return
		}
		next, err := start()
		if err != nil {
			m.exited(inst, "Firefox didn't start again: "+err.Error())
			return
		}
		inst.mu.Lock()
		inst.firefox = next
		inst.mu.Unlock()
	}
}

// sandboxProblem says why Firefox can't run inside bubblewrap here; "" when it can. A container
// that refuses user namespaces (Docker's defaults, an LXC without nesting) is the usual reason;
// the start then goes on without it and the status says so (decisions/188).
func sandboxProblem(in install) string {
	if in.bwrap == "" {
		return "bubblewrap (bwrap) isn't installed"
	}
	real, err := filepath.EvalSymlinks(in.firefox)
	if err != nil || !(strings.HasPrefix(real, "/usr/") || strings.HasPrefix(real, "/opt/")) {
		return "Firefox isn't installed under /usr or /opt"
	}
	truePath, err := exec.LookPath("true")
	if err != nil {
		return "no `true` command to test bubblewrap with"
	}
	out, err := exec.Command(in.bwrap, "--ro-bind", "/", "/", "--unshare-user", "--unshare-pid", truePath).CombinedOutput()
	if err != nil {
		line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		if line == "" {
			line = err.Error()
		}
		return "this system refuses bubblewrap: " + line
	}
	return ""
}

// bwrapArgs runs Firefox seeing only the system's programs and settings, its own home and profile,
// the display's socket and cookie, and the GPU: never the app's data folder (config.json with the
// saved passwords) or the library.
func bwrapArgs(in install, display int, xauth, home, profile string) []string {
	args := []string{in.bwrap, "--die-with-parent", "--new-session",
		"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try",
		"--ro-bind", "/usr", "/usr", "--ro-bind-try", "/opt", "/opt", "--ro-bind", "/etc", "/etc"}
	for _, d := range []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"} {
		fi, err := os.Lstat(d)
		switch {
		case err != nil:
		case fi.Mode()&os.ModeSymlink != 0:
			if target, err := os.Readlink(d); err == nil {
				args = append(args, "--symlink", target, d)
			}
		case fi.IsDir():
			args = append(args, "--ro-bind", d, d)
		}
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/dev/shm", "--tmpfs", "/tmp",
		"--ro-bind-try", "/sys", "/sys", "--ro-bind-try", "/var/cache/fontconfig", "/var/cache/fontconfig")
	// /etc/resolv.conf is often a link into /run (systemd-resolved, resolvconf).
	if target, err := filepath.EvalSymlinks("/etc/resolv.conf"); err == nil && !strings.HasPrefix(target, "/etc/") {
		dir := filepath.Dir(target)
		args = append(args, "--ro-bind-try", dir, dir)
	}
	sock := filepath.Join(x11SocketDir, "X"+strconv.Itoa(display))
	args = append(args, "--bind", sock, sock, "--ro-bind", xauth, xauth,
		"--bind", home, home, "--bind", profile, profile, "--chdir", home)
	if in.renderNode != "" {
		args = append(args, "--dev-bind", in.renderNode, in.renderNode)
	}
	return append(args, "--")
}
