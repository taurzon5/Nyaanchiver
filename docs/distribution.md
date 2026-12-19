# Distribution / installation

How the app is installed today and what is worth adding. Ordered by return on effort.

## Today

- **No AUR package.** `autoanimedownloader-bin` and `autoanimedownloader-git` belong to the
  original project and install its releases, not this repo's. Whether this repo gets its own is
  open in [v1.0.0](v1.0.0.md) (D7)
- **GitHub Releases zip** + `make install-user` / `sudo make install-system` / `sudo make
  install-global` (`infra/linux/Makefile`), or `install.sh` (curl | bash) wrapping `install-user`,
  or `install-system` with `--system` — see section 2; `install-lxc.sh` for a Debian LXC container
  (the system service plus, optionally, qBittorrent, the in-app browser and the library)
- **Windows** — a standalone exe, runs in the foreground, no service and no installer

An install made by `install.sh` (user or `--system`, so `install-lxc.sh` too) updates itself from
the web UI or `nyaanchiver update install`, and on its own with `auto_update`: the zip's Makefile
installs a systemd path unit that runs the new release's own `install.sh`
([decisions/280](agents/decisions/280-the-daemon-never-replaces-its-own-binary-it-writes.md)). The
other ways (`make install-global` by hand, Windows, Docker until an image is published) still have
no **automatic updates**.

## 1. Docker image on ghcr — biggest win

`docker/Dockerfile` already exists and is already built in CI (the integration job in `build.yml`),
but it's never published. For a headless daemon with a web UI (same shape as Sonarr/Radarr), the
homelab/NAS audience expects `docker compose up -d`.

Cost: ~15 lines in `.github/workflows/release.yml`, no new file, no new script to maintain.

```yaml
  release-docker:
    needs: build-frontend
    runs-on: ubuntu-latest
    permissions: { contents: read, packages: write }
    steps:
      - uses: actions/checkout@v4
      - uses: docker/setup-buildx-action@v3
      - uses: docker/login-action@v3
        with: { registry: ghcr.io, username: ${{ github.actor }}, password: ${{ secrets.GITHUB_TOKEN }} }
      - uses: docker/build-push-action@v6
        with:
          context: .
          file: docker/Dockerfile
          platforms: linux/amd64,linux/arm64
          push: true
          tags: |
            ghcr.io/taurzon5/nyaanchiver:${{ needs.build-frontend.outputs.version }}
            ghcr.io/taurzon5/nyaanchiver:latest
```

Win: installing, updating (`docker compose pull`) and uninstalling become one command, on any
distro, Synology, unRAID, TrueNAS. All that's missing is a README section with a ~10-line compose
file (a volume for `completed_anime_path` and one for the data, port 8091).

## 2. `install.sh` (curl | bash) — shipped

Serves whoever runs bare-metal outside Arch. `install.sh` at the repo root wraps the existing
`make install-user`, or with `--system` (as root, for a headless server or LXC container)
`make install-system`:

```bash
curl -fsSL https://raw.githubusercontent.com/taurzon5/Nyaanchiver/master/install.sh | bash
```

It shipped before the ghcr image: it depends on neither. It reads the latest release from the
GitHub API, picks the zip by its `_Linux_x86_v` / `_Linux_Arm64_v` suffix (so the project prefix in
the asset name can change in the rename without breaking it), checks the `.sha256` that `release.yml`
already publishes, and runs the `Makefile` inside the zip. `--version vX.Y.Z-rc.N` installs one
exact release and `--pre-release` the newest counting pre-releases; without them it stays on the
latest stable.

Checking the `.sha256` is **not optional** — it's curl straight into bash. Running the script
again updates (`install-user` or `install-system` stops the service, replaces the binaries and
starts it), and so does the app's built-in updater, which runs the new release's own `install.sh`
the same way.

## Evaluated and discarded

- **`go install`** — doesn't work. `dist/` is gitignored and the `//go:embed dist/*`
  (`src/internal/frontend/embed.go`) breaks without the bun build first. It would only work by
  committing `dist/`, which isn't worth it.
- **Homebrew** — there's no macOS build. Nothing to gain today.
- **Scoop / Winget** — Scoop is a JSON file in a bucket, cheap, but Windows today is a foreground
  exe with no service. It solves the wrong problem first; see the "proper Windows release" section
  in the TODO.
- **.deb / .rpm (nfpm)** — covers Debian/Ubuntu/Fedora with `apt install ./x.deb`, but without a
  hosted repo there are no automatic updates either. Docker covers that audience with less work.
- **Flatpak / Snap / Nix** — disproportionate weight for a daemon.
