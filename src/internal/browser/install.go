// Package browser runs the in-app browser: a Firefox ESR on a KasmVNC display, started by the app
// on demand and shown in a page of the web UI through the app's own port (the in-app browser spec,
// docs/superpowers/specs/2026-11-27-in-app-browser-design.md). It also keeps what that Firefox's
// gathering add-on reports: every title and link of the pages browsed there.
package browser

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Parts of the browser that can be missing, as Status.Missing names them.
const (
	PartKasmVNC       = "kasmvnc"
	PartFirefox       = "firefox"
	PartWindowManager = "window_manager"
)

// install is what was found on this machine for the browser. Empty strings are missing parts.
type install struct {
	// xvnc is KasmVNC's X server. Kasm installs it as Xkasmvnc too, a name TigerVNC doesn't use,
	// so that one is looked for first; a plain Xvnc counts only when it says it is KasmVNC.
	xvnc string
	// passwd is kasmvncpasswd, which writes the password file Xvnc reads.
	passwd string
	// www is the folder of KasmVNC's web client.
	www string
	// firefox is firefox-esr, or firefox. Only ESR loads the unsigned gathering add-on.
	firefox string
	esr     bool
	// wm maximizes Firefox to the display and follows its resizes; without one, Firefox opens at
	// its own size in a corner. Optional.
	wm string
	// bwrap is bubblewrap, used when this machine allows user namespaces. Optional.
	bwrap string
	// renderNode is the first /dev/dri/renderD* the app may open, for Firefox drawing on the GPU.
	renderNode string
}

// missing lists the parts the browser can't run without, then the optional ones it lacks.
func (in install) missing() []string {
	var out []string
	if in.xvnc == "" || in.passwd == "" || in.www == "" {
		out = append(out, PartKasmVNC)
	}
	if in.firefox == "" {
		out = append(out, PartFirefox)
	}
	if in.wm == "" {
		out = append(out, PartWindowManager)
	}
	return out
}

// runnable reports whether the parts the browser needs are all there (a window manager isn't
// needed).
func (in install) runnable() bool {
	return in.xvnc != "" && in.passwd != "" && in.www != "" && in.firefox != ""
}

// lookPath is exec.LookPath, swapped in tests.
var lookPath = exec.LookPath

// kasmWWWDirs are where KasmVNC's packages put the web client.
var kasmWWWDirs = []string{"/usr/share/kasmvnc/www", "/usr/local/share/kasmvnc/www"}

// renderNodeGlob finds the GPU render nodes.
var renderNodeGlob = "/dev/dri/renderD*"

// findInstall looks for every part on PATH and in the usual places.
func findInstall() install {
	var in install
	if p, err := lookPath("Xkasmvnc"); err == nil {
		in.xvnc = p
	} else if p, err := lookPath("Xvnc"); err == nil && isKasmXvnc(p) {
		in.xvnc = p
	}
	if p, err := lookPath("kasmvncpasswd"); err == nil {
		in.passwd = p
	}
	for _, dir := range kasmWWWDirs {
		if st, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && !st.IsDir() {
			in.www = dir
			break
		}
	}
	if p, err := lookPath("firefox-esr"); err == nil {
		in.firefox, in.esr = p, true
	} else if p, err := lookPath("firefox"); err == nil {
		in.firefox, in.esr = p, isESR(p)
	}
	if p, err := lookPath("matchbox-window-manager"); err == nil {
		in.wm = p
	}
	if p, err := lookPath("bwrap"); err == nil {
		in.bwrap = p
	}
	in.renderNode = findRenderNode()
	return in
}

// isKasmXvnc runs `Xvnc -version`, which KasmVNC answers with its name and TigerVNC with its own.
func isKasmXvnc(path string) bool {
	out, _ := exec.Command(path, "-version").CombinedOutput()
	return bytes.Contains(out, []byte("KasmVNC"))
}

// isESR asks a plain `firefox` whether it is an ESR build (Debian's firefox-esr is found first).
func isESR(path string) bool {
	out, _ := exec.Command(path, "--version").Output()
	return strings.Contains(strings.ToLower(string(out)), "esr")
}

// findRenderNode is the first render node this process can open for writing: one passed into the
// container and in a group the app's user is in.
func findRenderNode() string {
	nodes, _ := filepath.Glob(renderNodeGlob)
	for _, n := range nodes {
		f, err := os.OpenFile(n, os.O_RDWR, 0)
		if err != nil {
			continue
		}
		f.Close()
		return n
	}
	return ""
}
