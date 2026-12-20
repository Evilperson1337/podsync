import fs from "node:fs";

import { expect, test } from "@playwright/test";

import { ROUTES } from "../services/webui/routes.js";
import { readState } from "./support/fixture.mjs";
import { WORKSPACES, pathFor, waitForWorkspace } from "./support/workspaces.mjs";

const OUT = process.env.PODSYNC_A11Y_REVIEW_OUT || "";

async function layoutReport(page, width) {
  return page.evaluate((viewportWidth) => {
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
    return { width: viewportWidth, bodyWidth: document.body.scrollWidth, overflow };
  }, width);
}

async function keyboardAudit(page) {
  await page.evaluate(() => document.activeElement?.blur());
  const stops = [];
  const seen = new Set();
  let first = null;
  let trapped = false;
  let cycled = false;
  for (let i = 0; i < 250; i++) {
    await page.keyboard.press("Tab");
    const info = await page.evaluate(() => {
      const el = document.activeElement;
      if (!el || el === document.body || el === document.documentElement) return null;
      const all = [...document.querySelectorAll("*")];
      const style = getComputedStyle(el);
      const width = Number.parseFloat(style.outlineWidth) || 0;
      const visible = (style.outlineStyle !== "none" && width >= 1) || (style.boxShadow && style.boxShadow !== "none");
      return {
        index: all.indexOf(el),
        tag: el.tagName.toLowerCase(),
        name: (el.getAttribute("aria-label") || el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 80),
        focusVisible: Boolean(visible),
      };
    });
    if (!info) continue;
    if (first === null) first = info.index;
    else if (info.index === first) {
      cycled = true;
      break;
    }
    if (seen.has(info.index)) {
      trapped = true;
      break;
    }
    seen.add(info.index);
    stops.push(info);
  }
  return {
    stops: stops.length,
    order: stops.slice(0, 8).map((stop) => `${stop.tag}:${stop.name}`),
    focusHidden: stops.filter((stop) => !stop.focusVisible).map((stop) => `${stop.tag}:${stop.name}`),
    trapped,
    cycled,
  };
}

async function axAudit(page) {
  const client = await page.context().newCDPSession(page);
  const { nodes } = await client.send("Accessibility.getFullAXTree");
  await client.detach();
  const live = nodes.filter((node) => !node.ignored);
  const roles = {};
  for (const node of live) roles[node.role?.value] = (roles[node.role?.value] ?? 0) + 1;
  const landmarks = live
    .filter((node) => ["banner", "main", "navigation", "contentinfo", "search", "form"].includes(node.role?.value))
    .map((node) => ({ role: node.role.value, name: node.name?.value ?? "" }));
  const interactive = new Set(["button", "link", "textbox", "searchbox", "combobox", "checkbox", "radio", "slider", "tab", "switch", "menuitem"]);
  const unnamed = live
    .filter((node) => interactive.has(node.role?.value) && !String(node.name?.value ?? "").trim())
    .map((node) => node.role.value);
  const headings = live
    .filter((node) => node.role?.value === "heading")
    .map((node) => ({ level: node.properties?.find((property) => property.name === "level")?.value?.value, name: node.name?.value ?? "" }));
  const liveRegions = live
    .filter((node) => ["status", "alert", "log", "marquee", "timer"].includes(node.role?.value))
    .map((node) => node.role.value);
  return {
    landmarks: [...new Set(landmarks.map((landmark) => landmark.role))].sort(),
    mainLandmarks: landmarks.filter((landmark) => landmark.role === "main").length,
    bannerLandmarks: landmarks.filter((landmark) => landmark.role === "banner").length,
    navigationLandmarks: landmarks.filter((landmark) => landmark.role === "navigation").length,
    unnamed,
    headings: headings.map((heading) => `h${heading.level}:${heading.name}`),
    liveRegions: [...new Set(liveRegions)].sort(),
    roles: Object.fromEntries(Object.entries(roles).filter(([role]) => ["banner", "main", "navigation", "status", "alert"].includes(role))),
  };
}

async function reducedMotionAudit(page) {
  return page.evaluate(() => {
    const running = document.getAnimations().filter((animation) => animation.playState === "running").length;
    const long = [];
    for (const element of document.querySelectorAll("*")) {
      const style = getComputedStyle(element);
      const durations = [style.animationDuration, style.transitionDuration].flatMap((value) =>
        String(value)
          .split(",")
          .map((part) => Number.parseFloat(part) || 0),
      );
      if (durations.some((duration) => duration > 0.0000101)) {
        long.push({ tag: element.tagName.toLowerCase(), className: String(element.className), animation: style.animationDuration, transition: style.transitionDuration });
        if (long.length >= 5) break;
      }
    }
    return { running, long, animations: document.getAnimations().length };
  });
}

async function dialogAudit(page) {
  const results = {};
  for (const kind of ["dirty", "destructive"]) {
    const opener = page.locator(`[data-state-key="${kind}"]`);
    await opener.click();
    const dialog = page.locator("ps-confirm dialog[open]");
    await dialog.waitFor({ state: "visible", timeout: 10000 });
    const focused = await page.evaluate(() => {
      const active = document.activeElement;
      return { tag: active?.tagName.toLowerCase(), text: (active?.textContent || "").trim() };
    });
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
    const returned = await page.evaluate(() => {
      const active = document.activeElement;
      return active?.getAttribute("data-state-key") ?? active?.textContent?.trim() ?? "";
    });
    results[kind] = { initialFocus: focused, escapeClosed: true, focusReturnedToOpener: returned === kind };
  }
  return results;
}

test("accessibility review checks cover every workspace", async ({ page }) => {
  test.setTimeout(300000);
  const state = readState();
  const report = {};
  for (const route of ROUTES) {
    const spec = WORKSPACES[route.name];
    const url = `${state.baseURL}${pathFor(route)}`;
    await page.emulateMedia({ reducedMotion: "no-preference" });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(url, { waitUntil: "domcontentloaded" });
    await waitForWorkspace(page, route.name, spec);
    const keyboard = await keyboardAudit(page);
    const ax = await axAudit(page);

    await page.emulateMedia({ reducedMotion: "reduce" });
    await page.goto(url, { waitUntil: "domcontentloaded" });
    await waitForWorkspace(page, route.name, spec);
    const reducedMotion = await reducedMotionAudit(page);

    const reflow = {};
    for (const width of [640, 320]) {
      await page.setViewportSize({ width, height: width === 320 ? 844 : 900 });
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await waitForWorkspace(page, route.name, spec);
      reflow[width] = await layoutReport(page, width);
    }
    report[route.name] = { path: pathFor(route), keyboard, ax, reducedMotion, reflow };
  }

  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`${state.baseURL}/app/states`, { waitUntil: "domcontentloaded" });
  await waitForWorkspace(page, "states", WORKSPACES.states);
  const dialogs = await dialogAudit(page);
  const stateMotion = {};
  const stateReady = {
    loading: '.ps-states-preview [data-state="loading"]',
    progress: '.ps-notices [data-state="operations"]',
    offlinejob: '.ps-notices [data-state="offlinejob"]',
    success: '.ps-notices [data-state="toast"] .ps-notice',
  };
  for (const kind of Object.keys(stateReady)) {
    await page.locator(`[data-state-key="${kind}"]`).click();
    await page.locator(stateReady[kind]).waitFor({ state: "visible", timeout: 10000 });
    stateMotion[kind] = await reducedMotionAudit(page);
  }
  // A real workspace leave dialog: typing on Account and following a nav link asks with the
  // shared dialog; Escape stays on the page and returns focus to the opener link.
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await page.goto(`${state.baseURL}/app/account`, { waitUntil: "domcontentloaded" });
  await waitForWorkspace(page, "account", WORKSPACES.account);
  await page.getByLabel("Current password").fill("typed but not saved");
  const libraryLink = page.locator('ps-section-nav a[href="/app/"]');
  await libraryLink.click();
  const leaveDialog = page.locator("ps-confirm dialog[open]");
  await leaveDialog.waitFor({ state: "visible", timeout: 10000 });
  const leaveInitialFocus = await page.evaluate(() => (document.activeElement?.textContent ?? "").trim());
  await page.keyboard.press("Escape");
  await expect(leaveDialog).toHaveCount(0);
  const workspaceDialog = await page.evaluate(() => ({
    url: window.location.pathname,
    focusKey: document.activeElement?.getAttribute("data-key") ?? "",
    focusTag: document.activeElement?.tagName.toLowerCase() ?? "",
  }));
  workspaceDialog.initialFocus = leaveInitialFocus;
  report.dialogs = dialogs;
  report.workspaceDialog = workspaceDialog;
  report.stateMotion = stateMotion;
  if (OUT) fs.writeFileSync(OUT, JSON.stringify(report, null, 2));

  const failures = [];
  for (const [name, entry] of Object.entries(report)) {
    if (!entry.keyboard) continue;
    if (entry.keyboard.focusHidden.length) failures.push(`${name}: hidden focus on ${entry.keyboard.focusHidden.join(", ")}`);
    if (entry.keyboard.trapped) failures.push(`${name}: focus trap`);
    if (entry.keyboard.stops === 0) failures.push(`${name}: no keyboard stops`);
    if (!entry.keyboard.cycled) failures.push(`${name}: tab cycle not observed`);
    if (entry.ax.unnamed.length) failures.push(`${name}: unnamed ${entry.ax.unnamed.join(", ")}`);
    if (entry.ax.mainLandmarks !== 1) failures.push(`${name}: main landmarks ${entry.ax.mainLandmarks}`);
    if (entry.reducedMotion.running !== 0 || entry.reducedMotion.long.length) failures.push(`${name}: reduced motion ${JSON.stringify(entry.reducedMotion)}`);
    for (const width of ["640", "320"]) {
      if (entry.reflow[width].overflow.length) failures.push(`${name} at ${width}: overflow ${JSON.stringify(entry.reflow[width].overflow)}`);
      if (entry.reflow[width].bodyWidth > Number(width) + 1) failures.push(`${name} at ${width}: body width ${entry.reflow[width].bodyWidth}`);
    }
  }
  expect(failures, failures.join("\n")).toEqual([]);
  expect(report.dialogs.dirty.focusReturnedToOpener).toBe(true);
  expect(report.dialogs.destructive.focusReturnedToOpener).toBe(true);
  expect(report.dialogs.dirty.escapeClosed).toBe(true);
  expect(report.dialogs.destructive.escapeClosed).toBe(true);
  expect(report.workspaceDialog).toEqual({ url: "/app/account", focusKey: "link-library", focusTag: "a", initialFocus: "Keep editing" });
});
