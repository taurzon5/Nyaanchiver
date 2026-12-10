# 281. Root never acts as root where the service user can write: the runner reads the request as that user, checks the tag, and writes its result into a folder root owns

**Location:** `infra/linux/nyaanchiver-update.sh` — `as_owner` (`runuser -u <service user>`), the
`dd iflag=nofollow,nonblock bs=64 count=1` read, `TAG_RE`, the length check, `newer`, `REPO`,
`write_result`; `infra/linux/nyaanchiver-update-system.service` (`--result
/var/lib/nyaanchiver-update/update-result`, `PrivateTmp`); `infra/linux/Makefile` —
`UPDATE_RESULT_DIR`; `internal/updates/install.go` — `ValidTag`, `readSmall`; `cmd/daemon/main.go`
— `--version`. Tests: `TestUpdateRunnerRefusesWhatIsNotANewerTag`,
`TestUpdateRunnerNeverFollowsASymlinkedRequest`, `TestValidTag`,
`TestStatusDoesNotFollowASymlinkedRequest`.

**What it looks like:** the system runner is root, yet it reads a 10-byte file through
`runuser -u nyaanchiver -- dd iflag=nofollow,nonblock …` and removes it the same way. It parses the
version with a regex and compares it by hand in bash, though the daemon already refused anything
that isn't newer. And the result doesn't go next to the request, in the data folder the daemon can
read, but into `/var/lib/nyaanchiver-update/`, which needs its own folder and its own uninstall
step.

**Why it's right:** the request lives in a folder the service user owns, and the runner acts on it
as root. Whatever gets hold of the service user (a bug in the daemon, the in-app browser) can write
anything there.

- **Reading as the service user.** A request that is a symlink to `/etc/shadow` or to a FIFO would
  have root open it. Read with the service user's own rights, a symlink reaches only what that user
  could read anyway; `iflag=nofollow` refuses it outright and `nonblock` keeps a FIFO from hanging
  the runner. At most 64 bytes, first line, whitespace dropped. A content that isn't a tag is never
  echoed into the result, so nothing read through a link reaches a file the user can read.
- **Removed before anything runs**, as that user too, so the path unit doesn't fire again and a
  failing install doesn't loop.
- **The tag is checked again, as root.** `^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`, at most 40
  characters, then newer than what the installed daemon says (`nyaanchiver-daemon --version`, a
  root-owned binary, run before anything touches the data folder). The daemon's own checks don't
  count: the file may not come from the daemon. So the worst a compromised service user can ask
  is an official release, newer than the installed one, of `taurzon5/Nyaanchiver` (hard-coded,
  over https), never an old release with a known hole.
- **The result goes where root owns the folder.** Root writing into the service user's folder can be
  steered: a symlink named like the result (or its temporary file) would point the write at any
  file on the system. In `/var/lib/nyaanchiver-update/` (root's, 0755) the temporary file and the
  rename are root's alone; the file is 0644 so the daemon can read it. The user install's runner
  runs as the user, so its result can sit in the data folder.
- **`PrivateTmp`** keeps the runner's work folder away from the service user's `/tmp`.

**Don't "fix" by:**
- Reading or removing the request as root, even with `[ -L ]` first: between the test and the read
  the user can swap the file.
- Writing the result into the data folder in system mode "so the daemon reads it without a new
  folder": that is the write a symlink redirects.
- Dropping the runner's version check because the API already refuses downgrades: the API is not
  the only thing that can write the request.
- Loosening the tag pattern to take branches or other repos ("to test a fix"): the URL is built
  from it and runs as root. Install those by hand with `install.sh --version`.
- Echoing an invalid request's content into the result for debugging.
