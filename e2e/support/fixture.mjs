import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

export const E2E_DIR = process.env.PODSYNC_E2E_DIR || path.join(os.tmpdir(), "podsync-browser-suite");
export const STATE_FILE = path.join(E2E_DIR, "state.json");
export const AUTH_FILE = path.join(E2E_DIR, "auth.json");
export const PASSWORD = "PodsyncBrowserSuite123!";

export function readState() {
  return JSON.parse(fs.readFileSync(STATE_FILE, "utf8"));
}

export function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.unref();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      server.close((err) => (err ? reject(err) : resolve(port)));
    });
  });
}

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export async function waitForHttp(url, { timeoutMs = 30000, child } = {}) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    if (child && child.exitCode !== null) throw new Error(`process exited with code ${child.exitCode} before ${url} answered`);
    try {
      const response = await fetch(url, { redirect: "manual" });
      if (response.status >= 200 && response.status < 400) return;
      last = `HTTP ${response.status}`;
    } catch (err) {
      last = err.message;
    }
    await sleep(100);
  }
  throw new Error(`timed out waiting for ${url}: ${last}`);
}

export async function waitForPortClosed(port, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    try {
      await fetch(`http://127.0.0.1:${port}/login.html`, { redirect: "manual" });
    } catch {
      return true;
    }
    await sleep(100);
  }
  return false;
}
