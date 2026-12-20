import { expect } from "@playwright/test";

import { href } from "../../services/webui/routes.js";

export const WIDTHS = [390, 768, 1024, 1440];
export const PARAMS = { feedId: "news.daily", episodeId: "ep 1" };

// Each workspace's data-ready selector and one piece of real fixture data that proves it loaded.
// The keys must match ROUTES exactly; the coverage test in workspaces.spec.mjs fails when a route
// is added or removed.
export const WORKSPACES = {
  library: { ready: ".ps-library-card", text: "Morning News" },
  feed: { ready: ".ps-episode-table tbody tr", text: "The morning briefing" },
  episode: { ready: ".ps-episode-description p", text: "The morning briefing" },
  "add-feed": { ready: ".ps-add-feed-body:not([hidden])", text: "Find your source" },
  "feed-settings": { ready: ".ps-feed-config-body:not([hidden])", text: "Morning News" },
  setup: { ready: ".ps-empty-state", text: "Setup is complete" },
  publishing: { ready: ".ps-studio-rack li", text: "Morning News" },
  "publishing-feed": { ready: ".ps-studio-body:not([hidden])", text: "The morning briefing" },
  "metadata-review": { ready: ".ps-review-queue li", text: "Morning News" },
  "metadata-review-feed": { ready: ".ps-review-fields", text: "Morning Briefing (RSS)" },
  "metadata-review-episode": { ready: ".ps-review-fields", text: "Morning Briefing (RSS)" },
  ledger: { ready: ".ps-ledger h2", text: "Choose a podcast" },
  "ledger-feed": { ready: ".ps-ledger-list li", text: "The morning briefing" },
  "media-archive": { ready: ".ps-media-archive select", text: "Storage cleanup" },
  "publication-inspector": { ready: ".ps-publication-content h2", text: "Choose a publication" },
  "publication-feed": { ready: ".ps-publication-content h2", text: "Morning News" },
  "publication-opml": { ready: ".ps-publication-content h2", text: "OPML" },
  "signal-desk": { ready: "#signal-name", text: "Feed update failures" },
  "sunset-desk": { ready: ".ps-sunset-feeds li", text: "retired-show" },
  "engine-room": { ready: ".ps-engine-versions li", text: "2026.06.01" },
  "recovery-vault": { ready: ".ps-vault-backups li", text: "Rehearsal passed" },
  account: { ready: ".ps-account-body:not([hidden])", text: "Signed in" },
  states: { ready: ".ps-states-catalog button", text: "Shared states" },
};

export function pathFor(route) {
  const params = [...route.pattern.matchAll(/:([A-Za-z]+)/g)].map((found) => found[1]);
  if (params.length === 0) return route.pattern;
  return href(route.name, Object.fromEntries(params.map((name) => [name, PARAMS[name]])));
}

export async function waitForWorkspace(page, name, spec) {
  await page.locator(".ps-page h1").first().waitFor({ state: "visible", timeout: 15000 });
  await page.locator(spec.ready).first().waitFor({ state: "visible", timeout: 15000 });
  await expect(page.locator("main")).toContainText(spec.text);
  await expect(page.locator(".ps-error-panel")).toHaveCount(0);
}
