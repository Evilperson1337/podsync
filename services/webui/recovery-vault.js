// Recovery Vault: encrypted backups of the management database, their rehearsals, and the restore
// flow. Administrator-only (routes.js); the server checks every request itself.
//
// GET /api/v1/recovery lists the backups and the rehearsals that passed. A backup and a rehearsal
// run as operations. A restore is destructive, so it goes through the shared safeguard: the
// restore plan (GET .../restore-plan) is the backup's passing rehearsal, and the restore is sent
// with the plan's token and "restore <backup ID>" typed exactly (typed-confirm.js).
import { h } from "./components/base.js";
import { formatDate } from "./components/format.js";
import { fromOutcome, stateOf } from "./states.js";
import { typedConfirmation } from "./typed-confirm.js";

const VAULT_PATH = "/api/v1/recovery";

/** size writes a byte count for people. */
export function size(bytes) {
  if (bytes < 1024) return `${bytes} bytes`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MiB`;
}

/** latestRehearsal is the newest passing rehearsal of a backup, or null. */
export function latestRehearsal(rehearsals, backupId) {
  return rehearsals.filter((item) => item.backup_id === backupId).sort((a, b) => b.created_at.localeCompare(a.created_at))[0] ?? null;
}

export function mountRecoveryVault({ api, states, operations, search = "", replace }) {
  let mounted = true;
  let generation = 0;
  let planning = new URLSearchParams(search).get("restore") || "";
  let vault = null;
  const heading = h("h1", { tabindex: "-1" }, "Recovery Vault");
  const status = h("div", { class: "ps-vault-status" });
  const notice = h("div", { role: "status", class: "ps-vault-notice" });
  const create = h("button", { type: "button", class: "ps-primary", onclick: createBackup }, "Create backup");
  const keyHost = h("div", {});
  const backupsHost = h("div", {});
  const restoreHost = h("section", { class: "ps-vault-restore ps-vault-section", "aria-label": "Restore" });
  const page = h("div", { class: "ps-page ps-recovery-vault" },
    h("header", { class: "ps-vault-head" },
      h("p", { class: "ps-eyebrow" }, "Manage / Backup"),
      heading,
      h("p", { class: "ps-muted" }, "Encrypted backups of the management database: feeds, settings, users, the episode ledger and history. Media stays in storage; a backup records its checksums."),
      h("div", { class: "ps-vault-head-actions" }, create)),
    status, notice,
    h("section", { class: "ps-vault-section", "aria-labelledby": "vault-backups-heading" },
      h("h2", { id: "vault-backups-heading" }, "Backups"), keyHost, backupsHost),
    restoreHost);

  // refused shows a refusal in the server's words: a 4xx or 507 says what to change.
  function refused(outcome, host, fallback) {
    const said = outcome.status >= 400 && outcome.status < 500 && outcome.status !== 401 && outcome.status !== 403;
    const state = said || outcome.status === 507
      ? stateOf("failure", { message: outcome.body?.error?.message ?? fallback, correlationId: outcome.body?.correlation_id ?? "" })
      : (fromOutcome(outcome) ?? stateOf("failure", { message: fallback }));
    states.render(state, { host });
  }

  async function createBackup() {
    notice.replaceChildren();
    create.disabled = true;
    const outcome = await api.request(`${VAULT_PATH}/backups`, { method: "POST" });
    if (!mounted) return;
    create.disabled = false;
    if (!outcome.ok) return refused(outcome, notice, "The backup could not be started.");
    operations.track(outcome.body.operation_id, "Create encrypted backup");
    notice.replaceChildren(h("p", {}, "Backup started. It appears in the list when it finishes."));
  }

  async function rehearse(backup) {
    notice.replaceChildren();
    const outcome = await api.request(`${VAULT_PATH}/backups/${encodeURIComponent(backup.id)}/rehearse`, { method: "POST" });
    if (!mounted) return;
    if (!outcome.ok) return refused(outcome, notice, "The rehearsal could not be started.");
    operations.track(outcome.body.operation_id, `Rehearse ${backup.id}`);
    notice.replaceChildren(h("p", {}, "Rehearsal started. It decrypts the backup in a separate directory and checks it; live data is not touched."));
  }

  function choose(id) {
    planning = id;
    replace?.(id ? `?restore=${encodeURIComponent(id)}` : "");
    drawPlan();
  }

  function drawBackups() {
    create.disabled = !vault.enabled;
    keyHost.replaceChildren();
    if (vault.enabled && !vault.can_rehearse) {
      keyHost.append(h("p", { class: "ps-muted" }, "Rehearsing and restoring need the operator's private key. Set recovery.identity_file in the configuration file."));
    }
    if (!vault.enabled) {
      backupsHost.replaceChildren();
      return states.render(stateOf("empty", { heading: "Recovery Vault is not configured", message: "Add a [recovery] section with a private directory and the operator's age recipient to the configuration file, then restart Podsync." }), { host: backupsHost });
    }
    if (!vault.backups.length) {
      backupsHost.replaceChildren();
      return states.render(stateOf("empty", { heading: "No backups yet", message: "Create a backup to keep a copy of the management database." }), { host: backupsHost });
    }
    backupsHost.replaceChildren(h("ul", { class: "ps-vault-backups" }, vault.backups.map((backup) => {
      const passed = latestRehearsal(vault.rehearsals, backup.id);
      const actions = vault.can_rehearse
        ? [h("button", { type: "button", "aria-label": `Rehearse ${backup.id}`, onclick: () => rehearse(backup) }, "Rehearse"),
          passed ? h("button", { type: "button", "aria-label": `Plan restore of ${backup.id}`, onclick: () => choose(backup.id) }, "Plan restore") : null]
        : [];
      return h("li", { class: "ps-vault-backup", "data-backup": backup.id },
        h("div", {}, h("code", { class: "ps-vault-backup-id" }, backup.id), h("span", { class: "ps-muted" }, `${formatDate(backup.created_at)} · ${size(backup.size)}`)),
        h("span", { class: `ps-vault-rehearsal ps-status ${passed ? "tone-success" : "tone-neutral"}` }, passed ? `Rehearsal passed ${formatDate(passed.created_at)}` : "Not rehearsed"),
        h("div", { class: "ps-vault-actions" }, actions));
    })));
  }

  async function drawPlan() {
    restoreHost.replaceChildren();
    if (!planning) return;
    const id = planning;
    states.render(stateOf("loading"), { host: restoreHost });
    const outcome = await api.request(`${VAULT_PATH}/backups/${encodeURIComponent(id)}/restore-plan`);
    if (!mounted || id !== planning) return;
    if (!outcome.ok) {
      restoreHost.replaceChildren();
      return refused(outcome, restoreHost, "The restore plan could not be read.");
    }
    const plan = outcome.body;
    const result = h("div", { role: "status" });
    restoreHost.replaceChildren(
      h("h2", {}, `Restore ${plan.backup.id}`),
      h("p", {}, "Dry-run plan. The rehearsal below decrypted this backup in a separate directory and verified it; the restore rehearses it again before anything is replaced."),
      h("dl", { class: "ps-vault-plan" },
        h("dt", {}, "Backup created"), h("dd", {}, formatDate(plan.backup.created_at)),
        h("dt", {}, "Size"), h("dd", {}, size(plan.backup.size)),
        h("dt", {}, "Rehearsal passed"), h("dd", {}, formatDate(plan.rehearsal.created_at)),
        h("dt", {}, "Schema version"), h("dd", {}, String(plan.rehearsal.schema_version)),
        h("dt", {}, "Media checksums verified"), h("dd", {}, String(plan.rehearsal.media_objects)),
        h("dt", {}, "Database SHA-256"), h("dd", {}, h("code", {}, plan.rehearsal.database_sha256))),
      h("h3", {}, "What a restore does"),
      h("ul", { class: "ps-vault-effects" }, plan.effects.map((effect) => h("li", {}, effect))),
      typedConfirmation({ confirm: plan.confirm, actionLabel: "Restore this backup", onConfirm: (typed) => restore(plan, typed, result) }),
      result,
      h("button", { type: "button", onclick: () => { choose(""); create.focus(); } }, "Cancel"));
  }

  async function restore(plan, typed, result) {
    result.replaceChildren();
    const outcome = await api.request(`${VAULT_PATH}/backups/${encodeURIComponent(plan.backup.id)}/restore`, { method: "POST", body: { token: plan.token, confirm: typed } });
    if (!mounted) return;
    if (!outcome.ok) return refused(outcome, result, "The restore could not be started.");
    operations.track(outcome.body.operation_id, `Restore ${plan.backup.id}`);
    choose("");
    const said = "Restore started. Updates, downloads, hooks and webhook deliveries are paused while it rehearses the backup again, swaps the database, verifies it and reloads feeds and schedules. If verification fails, the previous database is restored automatically; if rollback cannot complete, Podsync stays in maintenance and asks for a restart. For a few seconds Podsync answers that it is under maintenance, and you may need to sign in again.";
    notice.replaceChildren(h("p", {}, said));
    states.announce(said);
  }

  async function load() {
    const mine = ++generation;
    const outcome = await api.request(VAULT_PATH);
    if (!mounted || mine !== generation) return;
    if (!outcome.ok) {
      states.render(fromOutcome(outcome) ?? stateOf("failure", { message: "The Recovery Vault could not be loaded." }), { host: status, onAction: (action) => action === "retry" && load() });
      return;
    }
    status.replaceChildren();
    vault = outcome.body;
    drawBackups();
  }

  const stop = operations.onFinish(load);
  const onVisible = () => document.visibilityState === "visible" && load();
  document.addEventListener("visibilitychange", onVisible);
  states.render(stateOf("loading"), { host: status });
  load();
  drawPlan();
  return {
    title: "Recovery Vault",
    heading,
    page,
    unmount() {
      mounted = false;
      generation++;
      stop();
      document.removeEventListener("visibilitychange", onVisible);
    },
  };
}
