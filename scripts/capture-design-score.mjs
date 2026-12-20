// Capture the P8-4 design-score evidence: real built app, deterministic fixture, every route at
// 1440 and 390 px. Writes screenshots and a JSON measurement record under docs/release/design-score.
//
// Usage: node scripts/capture-design-score.mjs
// Optional: PODSYNC_E2E_BROWSER_PATH=/usr/bin/brave node scripts/capture-design-score.mjs

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import AxeBuilder from "@axe-core/playwright";
import { chromium } from "@playwright/test";

import { ROUTES } from "../services/webui/routes.js";
import { WORKSPACES, pathFor } from "../e2e/support/workspaces.mjs";
import { readState } from "../e2e/support/fixture.mjs";
import globalSetup from "../e2e/global-setup.mjs";
import globalTeardown from "../e2e/global-teardown.mjs";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const outDir = path.join(repoRoot, "docs", "release", "design-score");
const widths = [1440, 390];
const tag = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

function layoutReport() {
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
  const styles = getComputedStyle(document.documentElement);
  const token = (name) => styles.getPropertyValue(name).trim();
  return {
    viewport: window.innerWidth,
    bodyWidth: document.body.scrollWidth,
    containers,
    overflow,
    visibleH1: [...document.querySelectorAll("h1")].filter(visible).map((heading) => heading.textContent.trim()),
    visibleTopHeaders: [...document.querySelectorAll("header.ps-top")].filter(visible).length,
    visiblePageHeaders: [...document.querySelectorAll("main .ps-page > header")].filter(visible).length,
    visibleHeaders: headers.map((header) => header.textContent.trim().slice(0, 80)),
    title: document.title,
    currentNav: document.querySelector('ps-section-nav [aria-current="page"]')?.textContent?.trim() ?? "",
    tokenBg: token("--bg"),
    tokenPanel: token("--panel"),
    tokenAccent: token("--accent"),
    tokenInk: token("--ink"),
    shellDisplay: getComputedStyle(document.querySelector("ps-app-shell")).display,
  };
}

async function countVisibleSkeletons(page) {
  return page.evaluate(() => {
    const visible = (element) => {
      const style = getComputedStyle(element);
      const rect = element.getBoundingClientRect();
      return style.display !== "none" && style.visibility !== "hidden" && rect.width > 0 && rect.height > 0;
    };
    return [...document.querySelectorAll("ps-skeleton")].filter(visible).length;
  });
}

async function waitForWorkspace(page, spec) {
  await page.locator(".ps-page h1").first().waitFor({ state: "visible", timeout: 15000 });
  await page.locator(spec.ready).first().waitFor({ state: "visible", timeout: 15000 });
  const text = await page.locator("main").textContent();
  if (!text.includes(spec.text)) throw new Error(`workspace is missing expected text: ${spec.text}`);
  if ((await page.locator(".ps-error-panel").count()) !== 0) throw new Error("workspace rendered an error panel");
  // Let a workspace finish replacing its loading skeleton. A skeleton still visible after this
  // wait is recorded in the measurements as a finding.
  try {
    await page.waitForFunction(() => {
      const visible = (element) => {
        const style = getComputedStyle(element);
        const rect = element.getBoundingClientRect();
        return style.display !== "none" && style.visibility !== "hidden" && rect.width > 0 && rect.height > 0;
      };
      return [...document.querySelectorAll("ps-skeleton")].every((element) => !visible(element));
    }, null, { timeout: 3000 });
  } catch {
    // recorded after the screenshot below
  }
}

await globalSetup();
fs.mkdirSync(outDir, { recursive: true });
const browser = await chromium.launch({
  headless: true,
  ...(process.env.PODSYNC_E2E_BROWSER_PATH ? { executablePath: process.env.PODSYNC_E2E_BROWSER_PATH } : {}),
});
const record = { generatedAt: new Date().toISOString(), fixture: "e2e/global-setup.mjs", widths, routes: {} };

try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await context.newPage();
  const state = readState();
  await page.goto(`${state.baseURL}/login.html?next=%2Fapp%2F`, { waitUntil: "domcontentloaded" });
  await page.getByLabel("Username").fill("admin");
  await page.getByLabel("Password").fill(state.password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL(/\/app\/(?:\?.*)?$/);
  await page.locator(".ps-page h1").first().waitFor({ state: "visible", timeout: 15000 });

  for (const route of ROUTES) {
    const spec = WORKSPACES[route.name];
    const urlPath = pathFor(route);
    record.routes[route.name] = { path: urlPath, title: route.title, widths: {} };
    for (const width of widths) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 });
      const pageErrors = [];
      const consoleErrors = [];
      const cspErrors = [];
      const failedRequests = [];
      const onPageError = (error) => pageErrors.push(String(error));
      const onConsole = (message) => {
        if (message.type() === "error" || message.type() === "warning") {
          const text = message.text();
          if (message.type() === "error") consoleErrors.push(text);
          if (/Content Security Policy|Refused to (load|execute|connect|apply|frame|style|script)/i.test(text)) cspErrors.push(text);
        }
      };
      const onRequestFailed = (request) => failedRequests.push(`${request.method()} ${request.url()} ${request.failure()?.errorText ?? ""}`);
      page.on("pageerror", onPageError);
      page.on("console", onConsole);
      page.on("requestfailed", onRequestFailed);
      try {
        await page.goto(`${state.baseURL}${urlPath}`, { waitUntil: "domcontentloaded" });
        await waitForWorkspace(page, spec);
        const visibleSkeletons = await countVisibleSkeletons(page);
        await page.screenshot({ path: path.join(outDir, `${route.name}-${width}.png`) });
        const layout = await page.evaluate(layoutReport);
        const linkColors = await page.evaluate(() => {
          const palette = new Set(["rgb(24, 22, 20)", "rgb(48, 36, 27)", "rgb(244, 233, 218)", "rgb(182, 164, 149)", "rgb(232, 170, 115)", "rgb(168, 195, 160)", "rgb(240, 161, 139)"]);
          const counts = {};
          const offPalette = [];
          for (const link of document.querySelectorAll("a")) {
            const style = getComputedStyle(link);
            const rect = link.getBoundingClientRect();
            if (style.display === "none" || style.visibility === "hidden" || rect.width === 0 || rect.height === 0) continue;
            const color = style.color;
            counts[color] = (counts[color] ?? 0) + 1;
            if (!palette.has(color)) offPalette.push({ text: (link.textContent || "").trim().replace(/\s+/g, " ").slice(0, 60), color });
          }
          return { counts, offPalette };
        });
        // Reload the deep link to confirm the stable-ID address restores the same workspace.
        await page.reload({ waitUntil: "domcontentloaded" });
        await waitForWorkspace(page, spec);
        const reloadUrl = page.url();
        const reloadH1 = await page.locator(".ps-page h1").first().textContent();
        let axeViolations = [];
        if (process.env.PODSYNC_SCORE_SKIP_AXE !== "1") {
          const results = await new AxeBuilder({ page }).withTags(tag).analyze();
          axeViolations = results.violations.map((violation) => ({
            id: violation.id,
            impact: violation.impact,
            nodes: violation.nodes.length,
          }));
        }
        record.routes[route.name].widths[width] = {
          screenshot: `docs/release/design-score/${route.name}-${width}.png`,
          layout,
          visibleSkeletons,
          linkColors,
          pageErrors,
          consoleErrors,
          cspErrors,
          failedRequests,
          reloadUrl,
          reloadH1: reloadH1.trim(),
          axeViolations,
        };
      } finally {
        page.off("pageerror", onPageError);
        page.off("console", onConsole);
        page.off("requestfailed", onRequestFailed);
      }
    }
  }
  await context.close();
} finally {
  await browser.close();
  await globalTeardown();
}

fs.writeFileSync(path.join(outDir, "measurements.json"), JSON.stringify(record, null, 2) + "\n");
console.log(`captured ${ROUTES.length} routes at ${widths.join(" and ")} px in ${path.relative(repoRoot, outDir)}`);
const failures = [];
for (const [name, entry] of Object.entries(record.routes)) {
  for (const width of widths) {
    const result = entry.widths[width];
    if (!result) continue;
    if (result.layout.overflow.length) failures.push(`${name}@${width}: overflow ${JSON.stringify(result.layout.overflow)}`);
    if (result.layout.bodyWidth > width + 1) failures.push(`${name}@${width}: body ${result.layout.bodyWidth}`);
    if (result.layout.visibleH1.length !== 1) failures.push(`${name}@${width}: h1 ${JSON.stringify(result.layout.visibleH1)}`);
    if (result.pageErrors.length) failures.push(`${name}@${width}: page errors ${result.pageErrors.join("; ")}`);
    if (result.cspErrors.length) failures.push(`${name}@${width}: CSP ${result.cspErrors.join("; ")}`);
    if (result.axeViolations.length) failures.push(`${name}@${width}: axe ${JSON.stringify(result.axeViolations)}`);
    if (new URL(result.reloadUrl).pathname !== entry.path) {
      failures.push(`${name}@${width}: reload path ${new URL(result.reloadUrl).pathname} != ${entry.path}`);
    }
  }
}
if (failures.length) {
  console.error(failures.join("\n"));
  process.exitCode = 1;
}
