# Release approval record

status: pending
owner: josh
date: pending
revision: 247bb55e4343e1ff67a6c6caa82636be5115919e

This record is required before anything is released. `scripts/check-release-approval.sh` reads the
four fields above and fails unless `status` is `approved`, `owner` and `date` are filled, and
`revision` is a commit that is an ancestor of the revision being released with no product changes
between them. Only release-package files under `docs/` and `scripts/`, plus
`.github/workflows/release.yml`, `Makefile` and `README.md`, may follow the approved revision.
`.github/workflows/release.yml` runs the same check before publishing images or artifacts for a
`v*` tag. The check is documented in `docs/release/deployment.md`.

## Candidate

- **Revision:** `247bb55e4343e1ff67a6c6caa82636be5115919e` (`admin-ui`, 282 commits after tag
  `v3.0.1`).
- **Scope:** the admin UI redesign phases 1 to 7 and the phase 8 release gates, as summarized in
  `docs/release/notes.md`. The release-package commits add only release-package files: `docs/`,
  `scripts/`, `.github/workflows/release.yml`, `Makefile` and `README.md`.
- **Version and tag:** not assigned. The repo owner selects the version and pushes the `v*` tag
  from the approved revision after signing.
- **Gate evidence:** `docs/release/README.md` links the notes, traceability, browser suite,
  accessibility, design score, security review, rehearsal and limitations.
- **Remaining limitations:** `docs/release/limitations.md`.
- **Deployment and rollback:** `docs/release/deployment.md`, `docs/release/rollback.md`.
- **Provider calls:** mocked throughout; no live provider calls or production data were used.

## Owner approval

Pending. The repo owner approves by changing the fields above to:

```text
status: approved
owner: josh
date: YYYY-MM-DD
revision: <released revision>
```

and recording the statement and signature below:

- **Statement:** pending.
- **Signature (repo owner):** pending.
- **Signed date:** pending.

Do not mark this record approved on the owner's behalf. While it is pending, the approval check
fails and the release workflow does not publish.
