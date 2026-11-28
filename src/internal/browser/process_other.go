//go:build !linux

package browser

import (
	"context"
	"os/exec"
)

// There is no KasmVNC for Windows or macOS: the browser is Linux only, and its page says so.
const supported = false

func setProcessGroup(*exec.Cmd) {}

func terminateGroup(cmd *exec.Cmd) { _ = cmd.Process.Kill() }
func killGroup(cmd *exec.Cmd)      { _ = cmd.Process.Kill() }

func launchInstance(context.Context, *Manager, install, Settings) (*instance, error) {
	return nil, ErrUnsupported
}
