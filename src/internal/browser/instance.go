package browser

import (
	"os/exec"
	"sync"
	"time"
)

// instance is one running browser: KasmVNC's display, the window manager and Firefox.
type instance struct {
	display     int
	startedAt   time.Time
	gpu         string
	sandboxed   bool
	sandboxNote string
	target      Target
	// scale is the pixel ratio Firefox was started at (user.js's devPixelsPerPx); under mu.
	scale float64
	// rescaling marks Firefox's next close as a restart for a new scale, which the watcher doesn't
	// count as a crash; under mu.
	rescaling bool

	mu       sync.Mutex
	stopping bool
	xvnc     *process
	wm       *process
	firefox  *process
}

// process is a started command and the channel its Wait closes.
type process struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// startProcess starts cmd and waits for it in the background.
func startProcess(cmd *exec.Cmd) (*process, error) {
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &process{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *process) exited() bool {
	if p == nil {
		return true
	}
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// end asks the process group to quit, then kills it after grace.
func (p *process) end(grace time.Duration) {
	if p == nil || p.exited() {
		return
	}
	terminateGroup(p.cmd)
	select {
	case <-p.done:
	case <-time.After(grace):
		killGroup(p.cmd)
		<-p.done
	}
}

// stop ends Firefox first, so it saves the session, then the window manager and the display.
func (i *instance) stop() {
	i.mu.Lock()
	i.stopping = true
	ff, wm, xvnc := i.firefox, i.wm, i.xvnc
	i.mu.Unlock()
	ff.end(10 * time.Second)
	wm.end(3 * time.Second)
	xvnc.end(5 * time.Second)
}

func (i *instance) isStopping() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.stopping
}
