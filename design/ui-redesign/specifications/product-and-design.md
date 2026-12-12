# Product and design specification

## Product intent
Podsync converts supported source channels into podcast publications. The redesign replaces everyday TOML edits with an authenticated listener experience and a privileged Publishing Studio. Keep the Go pipeline and existing subscription identities intact. Design goal: editorial, warm, tactile, information-rich, not a generic infrastructure dashboard.

## Information architecture
Top-level navigation: Overview, Library, Studio, Activity, Settings. Listener navigation exposes library, podcast/episode details, subscription management and account; administrative navigation exposes feed setup, metadata, audio processing, operations and control room. Contextual sidebar only shows destinations relevant to the current section. Show publication context only where it actually applies. Persistent player survives navigation; pause and clear protected presentation on session expiry. Deep links identify stable feed and episode IDs, never array positions. Support back/forward and draft continuity.

## Visual identity
Warm graphite background, walnut surfaces, copper accent, ivory text; diagonal grain and subtle record-groove/waveform motifs. Georgia-style editorial serif headings; system sans for controls and data. Square podcast artwork, minimal corner rounding, fine separators, generous open hierarchy. Use actual CSS in approved prototypes as canonical reference; shell colors are #181614 background, #211c18 panel, #483a30 line, #f4e9da ink, #b6a495 muted, #e8aa73 accent. Earlier publishing views use closely related #191613, #f4e8d8, #eeb17a; consolidate deliberately rather than accidentally introducing different themes. No external font files supplied. Semantic warning/error/success must include text and not depend on color alone. Use `assets/tokens.css` as proposed normalization, not a pixel-identical substitution.

## Components
App shell, section navigation, account menu, publication selector, artwork card, episode row/table, filter chips, status labels, inspector panel, revision-aware form, rule builder, waveform/audio preview, progress indicator, operation center, notification toast/banner, native modal confirmation, empty state, skeleton, error panel, accessible tab set. Prefer inline feedback for field errors, banners for persistent operational conditions, dialogs for consequential choices. Avoid modal spam and ornamental dashboards. Preserve the approved individual screens' visual hierarchy.

## Responsive and accessibility requirements
Design for 390/768/1024/1440px and test narrow/zoomed views as well. Tables become readable stacked entries or purposefully scrollable regions. Mobile navigation compact; do not duplicate headers. Maintain visible playback without obscuring controls. Label inputs, announce async results, keyboard-enable all functions, restore focus after dialogs, expose meaningful progress semantics, respect reduced motion, support WCAG 2.2 AA contrast and keyboard navigation. Full accessibility verification is a release requirement, not an already passed test.

## Shared states
Use V4 pattern library: loading, empty, no results, disconnected, degraded, expired session, denied permission, maintenance, unsaved changes, conflict, background operation, destructive action, success, failure, expired session with draft, offline job. Hide protected content when authentication/authorization fails. Preserve only eligible non-sensitive drafts in memory for same-account reauthentication; never reveal another user's drafts. Disconnection means stale evidence, not successful write. Reconcile unknown outcomes before retry. Rebase draft against server revision before separate save. Critical feedback should be actionable, persistent where needed, and accessible.
