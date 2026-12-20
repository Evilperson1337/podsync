import { spawn, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { E2E_DIR, PASSWORD, STATE_FILE, freePort, sleep, waitForHttp, waitForPortClosed } from "./support/fixture.mjs";

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

function run(command, args, { cwd = repoRoot, allowFailure = false } = {}) {
  const result = spawnSync(command, args, { cwd, encoding: "utf8", maxBuffer: 16 * 1024 * 1024 });
  if (result.status !== 0 && !allowFailure) {
    const detail = [result.stdout, result.stderr].filter(Boolean).join("\n");
    throw new Error(`${command} ${args.join(" ")} failed with code ${result.status}\n${detail}`);
  }
  return result;
}

function tail(file, lines = 40) {
  if (!fs.existsSync(file)) return "";
  const content = fs.readFileSync(file, "utf8").split("\n");
  return content.slice(-lines).join("\n");
}

async function runServerOnce(binary, configPath, adminPort, logPath) {
  const log = fs.openSync(logPath, "a");
  const child = spawn(binary, ["--config", configPath, "--no-config-watch"], {
    cwd: repoRoot,
    stdio: ["ignore", log, log],
  });
  try {
    await waitForHttp(`http://127.0.0.1:${adminPort}/login.html`, { timeoutMs: 30000, child });
    child.kill("SIGTERM");
    const exited = await new Promise((resolve) => {
      const timer = setTimeout(() => resolve(false), 15000);
      child.once("exit", () => {
        clearTimeout(timer);
        resolve(true);
      });
    });
    if (!exited) {
      child.kill("SIGKILL");
      throw new Error(`Podsync did not stop after importing the fixture\n${tail(logPath)}`);
    }
    if (child.exitCode !== 0) throw new Error(`Podsync import exited with ${child.exitCode}\n${tail(logPath)}`);
    await waitForPortClosed(adminPort);
  } finally {
    if (child.exitCode === null) child.kill("SIGKILL");
    fs.closeSync(log);
  }
}

function startServer(binary, configPath, adminPort, logPath) {
  const log = fs.openSync(logPath, "a");
  const child = spawn(binary, ["--config", configPath, "--no-config-watch"], {
    cwd: repoRoot,
    detached: true,
    stdio: ["ignore", log, log],
  });
  child.unref();
  fs.closeSync(log);
  return child;
}

async function cleanupOnFailure() {
  if (!fs.existsSync(STATE_FILE)) return;
  try {
    const state = JSON.parse(fs.readFileSync(STATE_FILE, "utf8"));
    if (state.serverPid) {
      try {
        process.kill(state.serverPid, "SIGTERM");
      } catch {
        // already gone
      }
      await sleep(500);
      try {
        process.kill(state.serverPid, "SIGKILL");
      } catch {
        // already gone
      }
    }
  } catch {
    // ignore
  }
  if (process.env.PODSYNC_E2E_KEEP !== "1") fs.rmSync(E2E_DIR, { recursive: true, force: true });
}

export default async function globalSetup() {
  fs.rmSync(E2E_DIR, { recursive: true, force: true });
  fs.mkdirSync(E2E_DIR, { recursive: true });
  const binDir = path.join(E2E_DIR, "bin");
  const fixtureDir = path.join(E2E_DIR, "fixture");
  fs.mkdirSync(binDir, { recursive: true });
  fs.mkdirSync(fixtureDir, { recursive: true });

  const binary = path.join(binDir, "podsync");
  const fixtureTool = path.join(binDir, "browserfixture");
  run("go", ["build", "-trimpath", "-o", binary, "./cmd/podsync"]);
  run("go", ["build", "-o", fixtureTool, "./e2e/fixture"]);

  const publicPort = await freePort();
  let adminPort = await freePort();
  while (adminPort === publicPort) adminPort = await freePort();
  run(fixtureTool, ["init", fixtureDir, String(publicPort), String(adminPort)]);
  const configPath = path.join(fixtureDir, "config.toml");

  try {
    await runServerOnce(binary, configPath, adminPort, path.join(E2E_DIR, "import.log"));
    run(fixtureTool, ["seed", fixtureDir]);
    const backup = run(binary, ["--config", configPath, "--backup"]);
    const backupLine = backup.stdout.split("\n").map((line) => line.trim()).find((line) => line.startsWith("{"));
    if (!backupLine) throw new Error(`--backup printed no JSON backup record\n${backup.stdout}\n${backup.stderr}`);
    const backupId = JSON.parse(backupLine).id;
    run(binary, ["--config", configPath, "--rehearse-backup", backupId]);

    const state = {
      baseURL: `http://127.0.0.1:${adminPort}`,
      publicURL: `http://127.0.0.1:${publicPort}`,
      adminPort,
      publicPort,
      fixtureDir,
      configPath,
      password: PASSWORD,
      backupId,
      logPath: path.join(E2E_DIR, "server.log"),
      serverPid: null,
    };
    const child = startServer(binary, configPath, adminPort, state.logPath);
    state.serverPid = child.pid;
    fs.writeFileSync(STATE_FILE, JSON.stringify(state, null, 2));
    await waitForHttp(`${state.baseURL}/login.html`, { timeoutMs: 30000, child });
  } catch (err) {
    console.error(err.message);
    const logPath = path.join(E2E_DIR, "server.log");
    if (fs.existsSync(logPath)) console.error(tail(logPath));
    await cleanupOnFailure();
    throw err;
  }
}
