# 189. The Docker image's browser variant is a Debian stage placed before the Alpine one

**Location:** `docker/Dockerfile` — the `runtime-browser` stage, then `runtime` (Alpine) last;
`docker/docker-compose.yml` — `build.target: ${NYAANCHIVER_IMAGE_TARGET:-${AAD_IMAGE_TARGET:-runtime}}`, `shm_size`; `install.sh`
— `install_browser` (the same parts for a system install).

**What it looks like:** two runtime images in one Dockerfile, one of them on another distribution,
the variant written *above* the default; a KasmVNC version and two sha256 sums hard-coded as build
arguments; and `shm_size: 1gb` on a service that, by default, runs no browser.

**Why it's right:**

- **KasmVNC has no build for Alpine 3.24** (Kasm's releases stop at Alpine 3.23; measured on
  2026-11-27), and Debian packages Firefox ESR, matchbox and bubblewrap. The user chose a Debian
  variant of the image over a second container, so the app starts the browser itself, the same code
  path as in the LXC (step 2 of
  [the spec](../../superpowers/specs/2026-11-27-in-app-browser-design.md)). The default stays the
  small Alpine image, for everyone who doesn't use the browser.
- **The Alpine stage must stay last:** CI (`.github/workflows/build.yml`) and a plain
  `docker build` build the last stage. Compose names it (`runtime`) so the variant is a one-line
  choice in `docker/.env`.
- **KasmVNC is pinned with its sha256** because nothing packages it: the build checks the `.deb`
  against the digest GitHub published for that asset. `install.sh --with-browser` reads the
  digest from the release JSON instead, since it installs the latest.
- **`/dev/shm`:** Firefox's processes share memory there and Docker's 64 MB default crashes tabs. A
  limit, not an allocation, so it costs the Alpine image nothing.

**Don't "fix" by:**
- Moving the browser stage last, or merging the two into one Debian image: CI starts shipping the
  browser variant, or everyone pays ~700 MB for a browser they don't use.
- Installing a KasmVNC Alpine 3.23 `.apk` on 3.24: its libraries don't match.
- Bumping `KASMVNC_VERSION` without both sums from that release's assets.
