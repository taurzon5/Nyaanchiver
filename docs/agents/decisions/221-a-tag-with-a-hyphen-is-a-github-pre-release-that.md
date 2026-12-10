# 221. A tag with a hyphen is a GitHub pre-release that only an explicit install option reaches

**Location:** `.github/workflows/release.yml` — `get_version` (the `prerelease` output), the `if:`
on "Update README download links", `prerelease:` on "Create Release"; `install.sh` — `--version`,
`--pre-release`, `RELEASE_API` and the `tr ',' '\n'` before the asset `sed`; `install-lxc.sh` —
`RELEASE_ARGS`, passed through to `install.sh`; `internal/updates/updates.go` — `releasePath`
(`releases/latest`), `Newer`. Tests: `TestNewer` (the `0.2.1-rc.1` cases).

**What it looks like:** a tag like `v0.2.1-rc.1` builds the same assets as a stable tag, yet the
README is not touched, the installers skip it unless told, and the update check never mentions it.
Re-running an installer without its option after installing an rc goes back to the latest stable,
which can be an older version. And `--pre-release` picks "the first zip for this architecture in
the release list" instead of reading the first release's tag.

**Why it's right:** a release candidate exists to be tried on one machine (the user's Debian LXC)
before everyone gets it. Everything that serves "everyone" reads GitHub's `releases/latest`, which
leaves pre-releases out by GitHub's own rule, so marking the release `prerelease: true` is the one
switch that keeps it away from the README, the default install and the update check together; no
code in those paths has to know the tag format. The rule for the flag is semver's: a `-` after
`X.Y.Z`. The README's download links are rewritten by the workflow on every stable tag; an rc
rewriting them would send everyone to the candidate, and the next stable's `sed` (which matches
`vX.Y.Z` only) would leave an `-rc.1` tail behind.

The installers keep no state between runs: each run asks GitHub afresh. Remembering "this machine
follows pre-releases" would need a file the installer owns, and the user would have to know how to
leave that channel; passing the option again is explicit, and the header of both scripts says a run
without it goes to the latest stable. The release list is newest first and `per_page=20` covers it;
taking the first matching asset (one field per line, so it works whether GitHub indents the JSON or
not) also skips a newest release that has no zip for this architecture. Without `jq` (not on a fresh
Debian) this is the parse the script can do; the checksum then comes from that same release's
`.sha256`, whichever release it is.

The update check needs no change: on `0.2.1-rc.1` it sees `0.2.0` from `releases/latest`, which
`Newer` rates older (no notice), and `0.2.1` once it ships, which is newer than its rc (notice).
Someone on an rc is not told about a later rc.

**Don't "fix" by:**
- Pointing the update check or the default install at `/releases` (the list) to "see everything":
  every stable user would be offered and given release candidates.
- Dropping the `if:` on the README step, or `prerelease: false` again: the README and
  `releases/latest` would follow the candidate.
- Remembering the channel in the installers: an option given once would silently stick.
- Taking the first `tag_name` of the list and then looking for its zip: a release still missing an
  architecture's zip would fail the install instead of falling back to the one before.

**Amendment (2026-12-07):** the release notes follow the same split. "Write release notes" in
`release.yml`, and step 2 of the release skill, count a stable tag's commits from the last **stable**
tag (`git describe --exclude='*-*'`), so `v0.2.2` after its rcs lists all that went out since
`v0.2.1`, not only what the last rc added; an rc still counts from the tag before it, rc or not.
Don't "fix" by dropping the exclude for stable tags: their notes would shrink to the last rc's
leftovers and their compare link would start at that rc.

**Amendment (see [#282](282-the-update-channel-follows-the-running-version.md)):** the update check
now has a channel (`update_channel`). On the stable channel it still reads `releases/latest`, as
above, and a stable install still never hears of an rc. The pre-release channel, which an install
on an rc gets by default, reads the release list and takes its highest version, so someone on an
rc **is** told about a later rc, and `Newer` orders rcs. The first "Don't fix by" now reads: don't
point the **stable** channel at the list. The installers still remember no channel; the daemon's
setting is config.json's, which the user sees and changes.
