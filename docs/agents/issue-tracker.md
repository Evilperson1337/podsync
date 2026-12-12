# Issue tracker: Local markdown

Issues for this repo live as markdown files in `docs/tickets/`. Wayfinder decision tickets live in `docs/wayfinder/tickets/`.

## Conventions

- One file per ticket: `docs/tickets/<ID>-<slug>.md`, where `<ID>` is the phase and number, such as `P2-2`.
- Each file starts with front matter: `id`, `title`, `phase`, `status` (`open` or `closed`), `assignee`, `depends_on`, and `source`.
- Triage state is recorded in a `triage:` field in the front matter, using the role strings in `triage-labels.md`.
- Comments and conversation history append to the bottom of the file under a `## Comments` heading.
- `docs/tickets/README.md` is the index. Keep it in step with the files.

## When a skill says "publish to the issue tracker"

Create a new file under `docs/tickets/`, using the next free ID in its phase.

## When a skill says "fetch the relevant ticket"

Read the file at the path the user gives, or find it by its ID under `docs/tickets/`.

## Wayfinding operations

Used by `/wayfinder`. Decision tickets follow the same convention, but live in `docs/wayfinder/tickets/`. The map is `docs/wayfinder/MAP.md`.

- **Child ticket**: a file in `docs/wayfinder/tickets/`, with a `label:` front-matter field recording its type (`wayfinder:research`, `wayfinder:grilling`, `wayfinder:task`, or `wayfinder:prototype`).
- **Blocking**: a `blocked_by:` field in the front matter. A ticket is unblocked when every ticket it lists is `closed`.
- **Frontier**: scan for files that are `open`, unblocked, and unassigned. The lowest ID wins.
- **Claim**: set `assignee:` and save before any work.
- **Resolve**: append the answer under `## Resolution`, set `status: closed`, then add a line to the map's "Decisions so far".
