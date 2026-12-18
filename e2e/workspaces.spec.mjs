import { expect, test } from "@playwright/test";

import { ROUTES, href, match } from "../services/webui/routes.js";
import { readState } from "./support/fixture.mjs";

const WIDTHS = [390, 768, 1024, 1440];
const PARAMS = { feedId: "news.daily", episodeId: "ep 1" };

// Each workspace's data-ready selector and one piece of real fixture data that proves it loaded.
// The keys must match ROUTES exactly; the coverage test below fails when a route is added or removed.
const WORKSPACES = {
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

function pathFor(route) {
  const params = [...route.pattern.matchAll(/:([A-Za-z]+)/g)].map((found) => found[1]);
  if (params.length === 0) return route.pattern;
  return href(route.name, Object.fromEntries(params.map((name) => [name, PARAMS[name]])));
}

async function waitForWorkspace(page, name, spec) {
  await page.locator(".ps-page h1").first().waitFor({ state: "visible", timeout: 15000 });
  await page.locator(spec.ready).first().waitFor({ state: "visible", timeout: 15000 });
  await expect(page.locator("main")).toContainText(spec.text);
  await expect(page.locator(".ps-error-panel")).toHaveCount(0);
}

async function layoutReport(page) {
  return page.evaluate(() => {
    const visible = (element) => {
      const style = getComputedStyle(element);
      const rect = element.getBoundingClientRect();
      return style.display !== "none" && style.visibility !== "hidden" && Number(style.opacity) !== 0 && rect.width > 0 && rect.height > 0;
    };
    const box = (element) => (element ? { scrollWidth: element.scrollWidth, clientWidth: element.clientWidth } : null);
    const stage = document.querySelector("main.ps-stage");
    const shell = document.querySelector("ps-app-shell");
    const page = document.querySelector("main .ps-page");
    const workspace = document.querySelector(".ps-workspace");
    const containers = {
      document: box(document.documentElement),
      body: box(document.body),
      shell: box(shell),
      workspace: box(workspace),
      stage: box(stage),
      page: box(page),
    };
    const overflow = Object.entries(containers).filter(([, value]) => value && value.scrollWidth > value.clientWidth + 1);
    const headers = [...document.querySelectorAll("header")].filter(visible);
    return {
      viewport: window.innerWidth,
      bodyWidth: document.body.scrollWidth,
      containers,
      overflow,
      visibleH1: [...document.querySelectorAll("h1")].filter(visible).map((heading) => heading.textContent.trim()),
      visibleTopHeaders: [...document.querySelectorAll("header.ps-top")].filter(visible).length,
      visiblePageHeaders: [...document.querySelectorAll("main .ps-page > header")].filter(visible).length,
      visibleHeaders: headers.map((header) => header.textContent.trim().slice(0, 80)),
    };
  });
}

test("the suite covers every route in ROUTES", () => {
  const names = ROUTES.map((route) => route.name).sort();
  expect(Object.keys(WORKSPACES).sort()).toEqual(names);
  for (const route of ROUTES) {
    const path = pathFor(route);
    expect(match(path)?.route.name, `${route.name} path ${path}`).toBe(route.name);
    expect(WORKSPACES[route.name], `readiness assertion for ${route.name}`).toBeTruthy();
  }
});

for (const route of ROUTES) {
  const spec = WORKSPACES[route.name];
  for (const width of WIDTHS) {
    test(`${route.name} at ${width}px renders with no horizontal scroll or duplicate header`, async ({ page }) => {
      expect(spec, `workspace ${route.name} has a data readiness check`).toBeTruthy();
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      const pageErrors = [];
      page.on("pageerror", (error) => pageErrors.push(String(error)));
      const state = readState();
      await page.goto(`${state.baseURL}${pathFor(route)}`, { waitUntil: "domcontentloaded" });
      await waitForWorkspace(page, route.name, spec);
      expect(pageErrors).toEqual([]);

      const report = await layoutReport(page);
      expect(report.overflow, `${route.name} at ${width}px horizontal overflow: ${JSON.stringify(report.overflow)}`).toEqual([]);
      expect(report.bodyWidth, `${route.name} at ${width}px body width`).toBeLessThanOrEqual(width + 1);
      expect(report.containers.document.scrollWidth, `${route.name} at ${width}px document scrollWidth`).toBeLessThanOrEqual(report.containers.document.clientWidth + 1);
      expect(report.containers.stage.scrollWidth, `${route.name} at ${width}px stage scrollWidth`).toBeLessThanOrEqual(report.containers.stage.clientWidth + 1);
      expect(report.visibleH1, `${route.name} at ${width}px should have one visible h1`).toHaveLength(1);
      expect(report.visibleTopHeaders, `${route.name} at ${width}px should have one shell header`).toBe(1);
      expect(report.visiblePageHeaders, `${route.name} at ${width}px should not duplicate the page header`).toBeLessThanOrEqual(1);
      expect(report.visibleHeaders.length, `${route.name} at ${width}px should have no extra header`).toBeLessThanOrEqual(2);
    });
  }
}
