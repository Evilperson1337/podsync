---
title: Configuration state ownership
label: wayfinder:grilling
mode: HITL
state: closed
blocked_by: 0005, 0007 (both closed)
assignee: josh
---

## Question

Which store owns each configuration field, and what role does TOML keep? The handoff proposes one authoritative owner per field, with TOML as bootstrap and import/export input. The question is how to draw that line without changing effective defaults, aliases, or raw presence.

## Resolution

Decided. Every configuration field has one owner.

- **Deployment setting** (TOML or environment, read-only in the UI): `server`, `storage`, `database`, `log`, `admin` (except `password_hash`), `signatures.root_dir`, `downloader.custom_binary`, the top-level Audiobookshelf `podcast_root`, and all environment overrides. The UI shows the effective value, its source (file, environment, or default), and the change steps.
- **Secret reference** (an environment variable or an operator-controlled file; the UI shows only set or unset): `tokens.*`, `admin.password_hash`, and the Rumble cookies path. Literal token values in TOML still load, with a startup warning.
- **Management setting** (store, editable in the UI): every `feeds.<id>` key, the global `cleanup` default, and `downloader.self_update` and `downloader.timeout`. TOML seeds the store once; later file changes to feeds are ignored with a warning, and only a previewed re-import applies them.
- **Named root**: a feed's Audiobookshelf directory is a deployment-defined root plus a relative subdirectory, chosen from a list. Absolute paths are never accepted from the UI.
- **Hooks**: management setting, but each feed picks commands from a deployment-defined allow-list. No arbitrary executables from the UI.
- **Precedence**: environment over file, file over default. Import keeps explicit `false` and empty values with their presence recorded, and the original alias keys go in an import record. Export writes canonical keys only, unless an unchanged feed is exported verbatim.

Not yet settled, carried to the map: the Audiobookshelf sub-keys beyond `directory`, and the second-pass audit findings. These don't change the tier model, but they affect the exact field list.
