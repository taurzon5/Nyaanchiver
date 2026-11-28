# 188. Firefox runs inside bubblewrap only where the system allows it, and says so when it doesn't

**Location:** `internal/browser/process_linux.go` — `sandboxProblem`, `bwrapArgs`, the start of
Firefox in `launchInstance`; `Status.Sandboxed` and `Status.SandboxNote` in
`internal/browser/manager.go`.

**What it looks like:** a security wrapper that silently isn't there: when the probe
(`bwrap --ro-bind / / --unshare-user --unshare-pid true`) fails, Firefox starts without it instead
of the start failing.

**Why it's right:** the user chose "bubblewrap where it works" (step 5 of
[the spec](../../superpowers/specs/2026-11-27-in-app-browser-design.md)). Measured on 2026-11-27 in a
Docker container with default settings: Docker refuses unprivileged user namespaces, so `bwrap`
fails ("No permissions to create a new namespace") and Firefox's own sandbox is down to its seccomp
filter. An LXC allows it or not depending on the container (Proxmox: `nesting=1`). Failing the start
there would make the browser unusable in the default Docker setup and in many LXCs, where the
container itself is already a wall around the app. So the start goes on, and `sandbox_note` carries
bwrap's own message, which the Browser page shows.

Inside bubblewrap Firefox sees `/usr`, `/opt`, `/etc`, `/sys` read-only, its home and profile under
`<data dir>/browser/`, the display's socket and cookie, the resolver's folder when
`/etc/resolv.conf` links into `/run`, and the GPU render node — never the rest of the data folder
(`config.json` with the qBittorrent password) or the library. A Firefox outside `/usr` or `/opt`
(a tarball in the home folder) runs without it, said the same way.

**Don't "fix" by:**
- Failing the start when bwrap fails: the default Docker install and many LXCs lose the browser.
- Binding the whole data folder "to be safe": Firefox would read `config.json` again.
- Dropping `--unshare-user`: bwrap then needs setuid root to make the other namespaces.
