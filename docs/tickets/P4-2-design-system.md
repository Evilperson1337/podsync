---
id: P4-2
title: Design system components from the handoff list
phase: 4
status: closed
assignee: josh
depends_on: P3-4
source: docs/wayfinder/PLAN.md, Phase 4, work package 4.2
---

## Goal

Build the components the handoff lists, and nothing else, as light-DOM custom elements, as decided in `0012` and `0015`.

## Acceptance criteria

- A component catalogue lists every component. Anything not in the handoff list needs an entry before it is built.
- Components are light-DOM custom elements that use the handoff's CSS tokens.
- Each component has a Node unit test, run under Node's built-in runner.

## Result

Done. Status: closed.

What was built:

- **20 components** in `services/webui/components/`, one ES module each, exactly the handoff list: app shell, section navigation, account menu, publication selector, artwork card, episode table, filter chips, status label, inspector, revision-aware form, rule builder, waveform, progress, operation center, notice (toast and banner), confirmation dialog, empty state, skeleton, error panel, and tabs. Tags use the `ps-` prefix. They are light-DOM custom elements with no build step. They render from properties, build nodes with `h()` (text never becomes markup), and emit bubbling `ps-*` events.
- **Shared base** (`base.js`): declared properties that re-render on set, attribute reflection for scalars, focus kept across re-renders, and `define()` that registers only where a registry exists. `format.js` holds date and duration formatting.
- **Styles**: `services/webui/tokens.css` (the handoff tokens) and `components.css`, which uses only those tokens. At 850px and below the sidebar becomes a compact bar, navigation becomes a select, and the episode table stacks. Reduced motion turns the skeleton shimmer off.
- **Catalogue**: `docs/ui/components.md` lists every component with its data, events and accessibility notes. Anything not listed needs an entry before it is built.
- **CI**: a new "UI tests" job runs the admin UI tests and the component tests under Node 24. Before this, CI ran no JS tests.

Choices that differ from the plain handoff wording:

1. The account menu takes `userRole` and the artwork card takes `heading`, because `role` and `title` are HTML attributes with their own meaning.
2. The account menu is a disclosure with a Sign out button, not an ARIA `menu`, which would need arrow-key menu handling.
3. Danger toasts use `role="alert"`, like danger banners.
4. During a conflict the revision form blocks Save and offers "Load the latest version", which emits `ps-reload`.
5. The error panel reads `correlation_id` from the top level of the `pkg/apierror` body.

Tests:

- `node --test` passes 85 component tests, including 7 for the fake DOM (`testing/dom.js`), which lets every component be tested by what it renders and emits. With the admin UI tests: 91 of 91.
- Each test was checked by breaking the code in 11 places, one at a time. Two breaks went unnoticed at first, and those tests were tightened until every break failed a test.
- All 20 modules were loaded in headless Chromium: 12 checks pass in a real DOM (SVG, modal dialog, focus restore, tab keys, live region, attributes on parsed elements). Screenshots at 1440 and 390 px found two layout bugs, both fixed.

`make test` passes. `golangci-lint run` reports 0 issues. No Go code changed.

Not done:

1. **The waveform range moves by keyboard only.** Mouse dragging is not built.
2. **A `role="status"` toast inserted with its text already present may not be announced** by every screen reader. P4-3 and P4-4 should keep one live container on the page and change its text, as the operation center does.
3. **The components are not used by any screen yet.** P4-1 serves them.
