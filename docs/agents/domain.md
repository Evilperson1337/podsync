# Domain docs

How the engineering skills should read this repo's domain documentation.

## Layout

This is a single-context repo:

```
/
├── GLOSSARY.md
├── docs/adr/        (created when the first ADR is needed)
└── docs/wayfinder/  (decisions for the UI redesign plan)
```

## Before exploring, read these

- **`GLOSSARY.md`** at the repo root. It defines the configuration tiers, access roles, storage terms, and the import record.
- **`docs/adr/`**, when it exists. Read the ADRs that touch the area you're working in.

If any of these don't exist, proceed without flagging it. The `domain-modeling` skill creates them lazily, when a term or a decision is first resolved.

## Use the glossary's vocabulary

When your output names a domain concept, such as in an issue title, a refactor proposal, or a test name, use the term as `GLOSSARY.md` defines it. Don't drift to synonyms the glossary says to avoid.

If the concept you need isn't in the glossary, either reconsider the wording or note the gap for `domain-modeling`.

## Flag ADR conflicts

If your output contradicts an existing ADR, say so explicitly rather than overriding it:

> _Contradicts ADR-0007 (event-sourced orders), but worth reopening because…_
