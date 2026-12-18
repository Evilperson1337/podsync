import { expect, test } from "@playwright/test";

import { ROUTES, match } from "../services/webui/routes.js";
import { readState } from "./support/fixture.mjs";
import { WIDTHS, WORKSPACES, pathFor, waitForWorkspace } from "./support/workspaces.mjs";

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
    const visibleSkeletons = [...document.querySelectorAll("ps-skeleton")].filter(visible).length;
    const palette = new Set(["rgb(24, 22, 20)", "rgb(48, 36, 27)", "rgb(244, 233, 218)", "rgb(182, 164, 149)", "rgb(232, 170, 115)", "rgb(168, 195, 160)", "rgb(240, 161, 139)"]);
    const offPaletteLinks = [...document.querySelectorAll("a")]
      .filter(visible)
      .map((link) => ({ text: (link.textContent || "").trim().replace(/\s+/g, " ").slice(0, 60), color: getComputedStyle(link).color }))
      .filter(({ color }) => !palette.has(color));
    return {
      viewport: window.innerWidth,
      bodyWidth: document.body.scrollWidth,
      containers,
      overflow,
      visibleSkeletons,
      offPaletteLinks,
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
      expect(report.visibleSkeletons, `${route.name} at ${width}px should have no loading skeleton after the workspace is ready`).toBe(0);
      expect(report.offPaletteLinks, `${route.name} at ${width}px links should use palette colours`).toEqual([]);
    });
  }
}
