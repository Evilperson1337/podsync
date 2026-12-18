import AxeBuilder from "@axe-core/playwright";
import { expect, test } from "@playwright/test";

import { ROUTES } from "../services/webui/routes.js";
import { STATES } from "../services/webui/states.js";
import { readState } from "./support/fixture.mjs";
import { WIDTHS, WORKSPACES, pathFor, waitForWorkspace } from "./support/workspaces.mjs";

const TAG = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];
const STATE_WIDTHS = [390, 1440];

// The shared states this suite expects to exercise. Adding a state to states.js fails the
// completeness test until its key, and its placement handling below, is covered here.
const STATE_KEYS = [
  "loading",
  "empty",
  "search",
  "offline",
  "degraded",
  "auth",
  "permission",
  "maintenance",
  "dirty",
  "conflict",
  "progress",
  "destructive",
  "success",
  "failure",
  "combined",
  "offlinejob",
];

function summarize(violations) {
  return violations.map((violation) => ({
    id: violation.id,
    impact: violation.impact,
    help: violation.help,
    helpUrl: violation.helpUrl,
    nodes: violation.nodes.map((node) => ({ target: node.target, html: node.html, failureSummary: node.failureSummary })),
  }));
}

async function axe(page) {
  const results = await new AxeBuilder({ page }).withTags(TAG).analyze();
  expect(summarize(results.violations), JSON.stringify(results.violations, null, 2)).toEqual([]);
}

test("the accessibility suite covers every route in ROUTES", () => {
  expect(Object.keys(WORKSPACES).sort()).toEqual(ROUTES.map((route) => route.name).sort());
});

test("the accessibility suite covers every state in STATES", () => {
  expect(STATE_KEYS.slice().sort()).toEqual(Object.keys(STATES).sort());
});

for (const route of ROUTES) {
  const spec = WORKSPACES[route.name];
  for (const width of WIDTHS) {
    test(`${route.name} at ${width}px has no WCAG 2.2 AA violations`, async ({ page }) => {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      const state = readState();
      await page.goto(`${state.baseURL}${pathFor(route)}`, { waitUntil: "domcontentloaded" });
      await waitForWorkspace(page, route.name, spec);
      await axe(page);
    });
  }
}

test("the states page exposes every shared state", async ({ page }) => {
  const state = readState();
  await page.goto(`${state.baseURL}/app/states`, { waitUntil: "domcontentloaded" });
  await waitForWorkspace(page, "states", WORKSPACES.states);
  const keys = await page.locator("[data-state-key]").evaluateAll((buttons) => buttons.map((button) => button.getAttribute("data-state-key")));
  expect(keys.sort()).toEqual(Object.keys(STATES).sort());
});

for (const kind of STATE_KEYS) {
  for (const width of STATE_WIDTHS) {
    test(`shared state ${kind} at ${width}px has no WCAG 2.2 AA violations`, async ({ page }) => {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      const state = readState();
      await page.goto(`${state.baseURL}/app/states`, { waitUntil: "domcontentloaded" });
      await waitForWorkspace(page, "states", WORKSPACES.states);
      await page.locator(`[data-state-key="${kind}"]`).click();
      const placement = STATES[kind].placement;
      if (placement === "dialog") {
        await page.locator("ps-confirm dialog[open]").waitFor({ state: "visible", timeout: 10000 });
      } else if (placement === "inline") {
        await page.locator(`.ps-states-preview [data-state="${kind}"]`).waitFor({ state: "visible", timeout: 10000 });
      } else if (placement === "banner") {
        await page.locator(`.ps-notices [data-state="${kind}"]`).waitFor({ state: "visible", timeout: 10000 });
      } else if (placement === "toast") {
        await page.locator('.ps-notices [data-state="toast"] .ps-notice').waitFor({ state: "visible", timeout: 10000 });
      } else if (placement === "operation") {
        await page.locator('.ps-notices [data-state="operations"]').waitFor({ state: "visible", timeout: 10000 });
        if (kind === "offlinejob") {
          await page.locator('.ps-notices [data-state="offlinejob"]').waitFor({ state: "visible", timeout: 10000 });
        }
      }
      await axe(page);
      if (placement === "dialog") {
        await page.keyboard.press("Escape");
        await expect(page.locator("ps-confirm dialog[open]")).toHaveCount(0);
      }
    });
  }
}
