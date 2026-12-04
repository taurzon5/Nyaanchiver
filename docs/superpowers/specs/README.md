# Specs

Only specs that have **not** been executed live here. Implemented ones were deleted; they
remain in git history. The decisions that came out of them live in
[decisions/](../../agents/decisions/index.md).

| Spec | Status |
|------|--------|
| [source-as-descriptor](2026-09-13-source-as-descriptor-design.md) | Designed, not executed — `v1.0.0` ([TODO](../../TODO.md), [checklist](../../v1.0.0.md)) |
| [direct-library-mode](2026-11-22-direct-library-mode-design.md) | PRs 1 (direct mode) and 2 (several download folders) merged into master, PR 2 without the per-folder swap marker; PRs 3–4 not started — no fixed release |
| [qbittorrent-backend](2026-11-23-qbittorrent-backend-design.md) | Steps 1 (the backend) and 2 (queue and limits) implemented and merged into master; step 3 (import) not scheduled. Questions answered — qBittorrent becomes the only client (rain is being dropped): the Web API backend, placement through renames; 5.0+ only; an import from rain designed but not a priority |
| [megapack-downloads](2026-11-23-megapack-downloads-design.md) | Steps 1 (recognition, cached file lists, franchise groups, the picker's mapping table) and 2 (file selection through qBittorrent, in the picker and from Downloads) built on master; steps 3–4 not started — megapack-first search order, franchise pages; the megapack queue was dropped on 2026-11-27 |
| [shoko-integration](2026-11-23-shoko-integration-design.md) | Step 1 (matching and the sync), full megapacks and downloading into Shoko's own import folders merged into master; steps 2–3 wait for the release filters — read a Shoko Server library: episodes already in Shoko are not downloaded, their files are judged by the release filters, upgrades listed but not downloaded by default |
| [download-procurement](2026-11-27-download-procurement-design.md) | Decided step by step with the user on 2026-11-27; built: qBittorrent only, Nyaa categories, matching with the review list, the daily sweep and search queue (step 2) — sources (Nyaa plus a TokyoTosho fallback, every anime category, separate sections for books, pictures, OST and live action), the daily sweep and search queue, matching with the native title and a review list, kinds of release, filters, WEB and BD rankings, upgrades, qBittorrent only, the library layout |
| [in-app-browser](2026-11-27-in-app-browser-design.md) | Decided step by step with the user on 2026-11-27, built and merged into master on 2026-11-28 — Firefox ESR on KasmVNC in a page of the app (LXC, Docker variant, desktop), started on demand, uBlock Origin and a gathering add-on per profile, the gathered list and "Send to anime…", bubblewrap, KasmVNC access modes; no CLI for now |
| [learned-priorities](2026-12-02-learned-priorities-design.md) | Decided with the user on 2026-12-02, not built — proposes an order for the Priorities lists (resolutions, families, and each family's sources, codecs, fansubs, audio), per download queue, from the releases clicked or sent in the in-app browser; keeps only the fields the ranking reads (no URL, page, tracker, anime or exact time); a habits page; encrypted export |
| [release-filters](2026-11-23-release-filters-design.md) | Step 1 (what was downloaded) merged into master, without the `.mkv` track read; steps 2–6 not started — release filters (autobrr-style) on app-made lists, a daily Nyaa sweep and a scheduled search queue, upgrades with a Replaced page, and the anime page's downloaded-torrents section |

