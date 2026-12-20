import fs from "node:fs";

import { E2E_DIR, STATE_FILE, sleep, waitForPortClosed } from "./support/fixture.mjs";

export default async function globalTeardown() {
  let state = null;
  if (fs.existsSync(STATE_FILE)) {
    try {
      state = JSON.parse(fs.readFileSync(STATE_FILE, "utf8"));
    } catch {
      state = null;
    }
  }
  if (state?.serverPid) {
    try {
      process.kill(state.serverPid, "SIGTERM");
    } catch {
      // already gone
    }
    for (let i = 0; i < 50; i++) {
      try {
        process.kill(state.serverPid, 0);
      } catch {
        break;
      }
      await sleep(100);
    }
    try {
      process.kill(state.serverPid, "SIGKILL");
    } catch {
      // already gone
    }
    if (state.adminPort) await waitForPortClosed(state.adminPort, 3000);
  }
  if (process.env.PODSYNC_E2E_KEEP !== "1") fs.rmSync(E2E_DIR, { recursive: true, force: true });
}
