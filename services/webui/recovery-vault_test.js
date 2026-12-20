import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { latestRehearsal, mountRecoveryVault, size } from "./recovery-vault.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};
const button = (root, name) => root.querySelectorAll("button").find((node) => (node.getAttribute("aria-label") ?? node.textContent) === name);
const BACKUP = "backup-20261213T100000Z-1.age";
const OLDER = "backup-20261212T100000Z-1.age";

// VAULT is GET /api/v1/recovery as services/admin/vault_api.go gives it.
const VAULT = {
  enabled: true,
  can_rehearse: true,
  backups: [{ id: BACKUP, size: 4096, created_at: "2026-12-13T10:00:00Z" }, { id: OLDER, size: 2048, created_at: "2026-12-12T10:00:00Z" }],
  rehearsals: [{ id: "rehearsal-1", backup_id: BACKUP, backup_sha256: "b", database_sha256: "d".repeat(64), schema_version: 15, media_objects: 3, created_at: "2026-12-13T11:00:00Z" }],
};
// PLAN is GET .../restore-plan.
const PLAN = { backup: VAULT.backups[0], rehearsal: VAULT.rehearsals[0], effects: ["The management database is replaced by the backup's."], token: "t-restore", confirm: `restore ${BACKUP}` };

function setup({ vault = VAULT, answers = {}, search = "" } = {}) {
  const calls = [], followed = [], paths = [];
  const finish = new Set();
  const api = {
    request: async (path, { method = "GET", body } = {}) => {
      calls.push({ method, path, body });
      const answer = answers[`${method} ${path}`];
      if (answer) return answer;
      if (path.endsWith("/restore-plan")) return { ok: true, status: 200, body: PLAN };
      if (method === "POST") return { ok: true, status: 202, body: { operation_id: "op-1" } };
      return { ok: true, status: 200, body: vault };
    },
  };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/recovery-vault", search } });
  const view = mountRecoveryVault({ api, states, search, replace: (path) => paths.push(path),
    operations: { track: (...args) => followed.push(args), onFinish: (fn) => { finish.add(fn); return () => finish.delete(fn); } } });
  shell.stage.append(view.page);
  return { page: view.page, view, calls, followed, paths, finish };
}

function type(page, text) {
  const input = page.querySelector(".ps-typed-confirm input");
  input.value = text;
  input.dispatchEvent(new Event("input"));
}

test("helpers", () => {
  assert.equal(size(512), "512 bytes");
  assert.equal(size(4096), "4.0 KiB");
  assert.equal(latestRehearsal(VAULT.rehearsals, BACKUP).id, "rehearsal-1");
  assert.equal(latestRehearsal(VAULT.rehearsals, OLDER), null);
});

test("backups list their rehearsal, and only a rehearsed backup offers a restore plan", async () => {
  const { page } = setup();
  await settle();
  const rows = page.querySelectorAll(".ps-vault-backup");
  assert.equal(rows.length, 2);
  assert.match(rows[0].textContent, /Rehearsal passed/);
  assert.match(rows[1].textContent, /Not rehearsed/);
  assert.ok(rows[0].querySelector(".ps-vault-rehearsal.ps-status"));
  assert.ok(button(page, `Plan restore of ${BACKUP}`));
  assert.equal(button(page, `Plan restore of ${OLDER}`), undefined);
  assert.ok(button(page, `Rehearse ${OLDER}`));
});

test("create and rehearse start tracked operations", async () => {
  const { page, calls, followed } = setup();
  await settle();
  button(page, "Create backup").click();
  await settle();
  button(page, `Rehearse ${OLDER}`).click();
  await settle();
  assert.deepEqual(calls.filter((call) => call.method === "POST").map((call) => call.path), ["/api/v1/recovery/backups", `/api/v1/recovery/backups/${OLDER}/rehearse`]);
  assert.deepEqual(followed, [["op-1", "Create encrypted backup"], ["op-1", `Rehearse ${OLDER}`]]);
});

test("a space refusal shows the space it needs", async () => {
  const refusal = { ok: false, status: 507, method: "POST", body: { error: { kind: "insufficient_storage", message: "restore rehearsal requires 8192 free bytes; 100 bytes are available" } } };
  const { page } = setup({ answers: { [`POST /api/v1/recovery/backups/${OLDER}/rehearse`]: refusal } });
  await settle();
  button(page, `Rehearse ${OLDER}`).click();
  await settle();
  assert.match(page.textContent, /requires 8192 free bytes/);
});

test("the restore shows its dry-run plan and runs only with the phrase typed exactly", async () => {
  const { page, calls, followed, paths } = setup();
  await settle();
  button(page, `Plan restore of ${BACKUP}`).click();
  await settle();
  assert.deepEqual(paths, [`?restore=${encodeURIComponent(BACKUP)}`], "the open plan survives a reload");
  assert.match(page.textContent, /Dry-run plan/);
  assert.match(page.textContent, /Media checksums verified3/);
  assert.match(page.textContent, /replaced by the backup's/);
  assert.ok(page.querySelector(".ps-vault-effects"), "restore effects use a styled list");
  assert.match(page.querySelector(".ps-typed-confirm label").textContent, new RegExp(`Type restore ${BACKUP.replaceAll(".", "\\.")} to confirm`));
  const go = button(page, "Restore this backup");
  for (const near of [BACKUP, `Restore ${BACKUP}`, `restore  ${BACKUP}`, `restore ${OLDER}`]) {
    type(page, near);
    assert.equal(go.disabled, true, near);
  }
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.equal(calls.some((call) => call.path.endsWith("/restore")), false, "a near miss sends nothing");

  type(page, `restore ${BACKUP}`);
  assert.equal(go.disabled, false);
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.deepEqual(calls.find((call) => call.path.endsWith("/restore")), { method: "POST", path: `/api/v1/recovery/backups/${BACKUP}/restore`, body: { token: "t-restore", confirm: `restore ${BACKUP}` } });
  assert.deepEqual(followed, [["op-1", `Restore ${BACKUP}`]]);
  assert.match(page.textContent, /sign in again/);
  assert.equal(page.querySelector(".ps-typed-confirm"), null, "the plan closes once the restore starts");
});

test("a refused restore keeps the plan and says why", async () => {
  const refusal = { ok: false, status: 409, method: "POST", body: { error: { kind: "conflict", message: "A restore runs only when nothing else is running, and this is: Update news." } } };
  const { page } = setup({ search: `?restore=${BACKUP}`, answers: { [`POST /api/v1/recovery/backups/${BACKUP}/restore`]: refusal } });
  await settle();
  type(page, `restore ${BACKUP}`);
  page.querySelector(".ps-typed-confirm").dispatchEvent(new Event("submit"));
  await settle();
  assert.match(page.textContent, /nothing else is running/);
  assert.ok(page.querySelector(".ps-typed-confirm"));
});

test("an unconfigured vault or a missing key says what to set", async () => {
  let { page } = setup({ vault: { enabled: false, can_rehearse: false, backups: [], rehearsals: [] } });
  await settle();
  assert.match(page.textContent, /Recovery Vault is not configured/);
  assert.equal(button(page, "Create backup").disabled, true);
  reset();
  ({ page } = setup({ vault: { ...VAULT, can_rehearse: false } }));
  await settle();
  assert.match(page.textContent, /recovery\.identity_file/);
  assert.equal(button(page, `Rehearse ${OLDER}`), undefined);
  assert.equal(button(page, `Plan restore of ${BACKUP}`), undefined);
});

test("finished operations refresh the list, and unmount stops that", async () => {
  const { view, calls, finish } = setup();
  await settle();
  const before = calls.length;
  for (const fn of finish) fn();
  await settle();
  assert.equal(calls.length, before + 1);
  view.unmount();
  assert.equal(finish.size, 0);
});
