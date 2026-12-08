# A refused second daemon could open the running one's web UI

Found on 2026-12-07 while fixing the review's P14 (one daemon per data folder,
[decisions/255](../agents/decisions/255-one-daemon-per-data-folder-the-daemon-holds.md)). Not started.
Delete this file when it is fixed or dropped.

## The idea

The desktop menu entry starts a daemon. While the service already runs, that second daemon now
leaves before touching anything ("Not starting: another daemon is already running"), which is
right, but the user who clicked the menu entry sees nothing happen. It could open the running
daemon's web UI in the browser instead, as a first start does.

## What to check

- Which address: the running daemon's port may differ from the second one's `PORT`; the lock file
  or `daemon.pid` would need to carry it, or the second daemon reads the saved config.
- Only with a display (`daemon.HasDisplay`), never from a service or a headless start.
- Don't open a browser when the second start came from a script or `nyaanchiver start`.
