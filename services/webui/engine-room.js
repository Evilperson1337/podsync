// Engine Room: the downloader binaries Podsync keeps, which one runs, self-update, and the hooks a
// feed may run. Administrator-only (routes.js); the server checks every request itself.
//
// GET /api/v1/engine gives the kept versions, newest first, then the deployment's own binary
// ("system"), and the recent changes. Rolling back and pinning ask first, with a plain
// confirmation: they change what every download runs. Self-update is shown, not changed here: it
// is the management setting downloader.self_update. The allowed hooks come from the configuration
// document (GET /api/config), where the deployment lists them in [[hooks.allow]].
import { h } from "./components/base.js";
import "./components/confirm.js";
import { formatDate } from "./components/format.js";
import { allowedHooks } from "./feed-settings.js";
import { fromOutcome, stateOf } from "./states.js";

const ENGINE_PATH = "/api/v1/engine";

const ACTIONS = {
  installed: "Installed",
  pruned: "Removed, keeping the newest three",
  rolled_back: "Rolled back to",
  pinned: "Pinned",
  unpinned: "Unpinned",
};

/** label names a version as the page shows it. */
export function label(id) {
  return id === "system" ? "Deployment binary" : id;
}

/**
 * statusOf is a version's state in words: what runs, what is held, what cannot run.
 * @param {{id: string, pinned: boolean, available: boolean}} version
 * @param {string} running
 */
export function statusOf(version, running) {
  const words = [];
  if (version.id === running) words.push("Running");
  if (version.pinned) words.push("Pinned");
  if (!version.available) words.push("Missing from disk");
  return words.join(" · ") || "Kept";
}

export function mountEngineRoom({ api, states }) {
  let mounted = true;
  let generation = 0;
  let snapshot = null;
  const heading = h("h1", { tabindex: "-1" }, "Engine Room");
  const confirm = h("ps-confirm");
  const status = h("div", { class: "ps-engine-status-host" });
  const notice = h("div", { role: "status", class: "ps-engine-notice" });
  const updateHost = h("div", { class: "ps-engine-update" });
  const versionsHost = h("div", {});
  const historyHost = h("div", {});
  const hooksHost = h("div", {});
  const page = h(
    "div",
    { class: "ps-page ps-engine-room" },
    h("header", { class: "ps-engine-head" },
      h("p", { class: "ps-eyebrow" }, "Manage / Engine"),
      heading,
      h("p", { class: "ps-muted" }, "Podsync keeps the last three downloader versions it fetched, beside the deployment's own binary, so a bad release can be rolled back.")),
    status,
    notice,
    h("section", { class: "ps-engine-section", "aria-labelledby": "er-update" }, h("h2", { id: "er-update" }, "Self-update"), updateHost),
    h("section", { class: "ps-engine-section", "aria-labelledby": "er-versions" }, h("h2", { id: "er-versions" }, "Downloader versions"), versionsHost),
    h("section", { class: "ps-engine-section", "aria-labelledby": "er-history" }, h("h2", { id: "er-history" }, "Recent changes"), historyHost),
    h("section", { class: "ps-engine-section", "aria-labelledby": "er-hooks" }, h("h2", { id: "er-hooks" }, "Allowed hooks"), hooksHost),
    confirm,
  );

  function drawUpdate() {
    let text;
    if (snapshot.custom_binary) text = "Off. The deployment sets downloader.custom_binary, which always runs, so versions cannot be changed here.";
    else if (snapshot.self_update) text = `On. Podsync checks for a new yt-dlp release every 24 hours and keeps the newest ${snapshot.keep}. A pinned version is never replaced.`;
    else text = "Off. Nothing is fetched. An administrator turns it on with the management setting downloader.self_update; it applies after a restart.";
    updateHost.replaceChildren(h("p", {}, text));
  }

  function drawVersions() {
    const pinned = snapshot.versions.find((version) => version.pinned);
    const rows = snapshot.versions.map((version) => {
      const name = label(version.id);
      const actions = [];
      if (!snapshot.custom_binary) {
        if (version.id !== snapshot.running && version.available && !pinned) {
          actions.push(h("button", { type: "button", onclick: () => rollback(version) }, `Roll back to ${name}`));
        }
        if (version.pinned) actions.push(h("button", { type: "button", onclick: unpin }, `Unpin ${name}`));
        else if (version.available && !pinned) actions.push(h("button", { type: "button", onclick: () => pin(version) }, `Pin ${name}`));
      }
      const stateText = statusOf(version, snapshot.running);
      const tone = !version.available ? "warning" : version.id === snapshot.running ? "success" : version.pinned ? "info" : "neutral";
      return h(
        "li",
        { class: "ps-engine-version", "data-version": version.id },
        h("div", {}, h("strong", {}, name), version.installed_at ? h("span", { class: "ps-muted" }, ` installed ${formatDate(version.installed_at)}`) : h("span", { class: "ps-muted" }, " from the deployment")),
        h("span", { class: `ps-engine-status ps-status tone-${tone}` }, stateText),
        h("div", { class: "ps-engine-actions" }, actions),
      );
    });
    const list = h("ul", { class: "ps-engine-versions", "aria-label": "Downloader versions" }, rows);
    if (!pinned) return versionsHost.replaceChildren(list);
    versionsHost.replaceChildren(h("p", { class: "ps-muted" }, `${label(pinned.id)} is pinned: it runs, it is never removed, and self-update does not replace it. Unpin it to roll back.`), list);
  }

  function drawHistory() {
    if (!snapshot.history.length) return historyHost.replaceChildren(h("p", { class: "ps-muted" }, "No changes yet."));
    historyHost.replaceChildren(
      h(
        "ul",
        { class: "ps-engine-history" },
        snapshot.history.map((event) =>
          h(
            "li",
            {},
            h("time", { datetime: event.recorded_at }, formatDate(event.recorded_at)),
            h("span", {}, `${ACTIONS[event.action] ?? event.action} ${label(event.version)}${event.previous ? ` (was ${label(event.previous)})` : ""}${event.actor ? ` by ${event.actor}` : ""}`),
            event.detail ? h("span", { class: "ps-muted" }, event.detail) : null,
          ),
        ),
      ),
    );
  }

  function drawHooks(document) {
    const hooks = allowedHooks(document);
    hooksHost.replaceChildren(
      h("p", { class: "ps-muted" }, "A feed's hooks can only run these commands. The deployment lists them in [[hooks.allow]] in the configuration file; they cannot be added here."),
      hooks.length
        ? h("ul", { class: "ps-engine-hooks" }, hooks.map((hook) => h("li", {}, h("strong", {}, hook.name), h("code", {}, hook.command))))
        : h("p", {}, "No hooks are allowed."),
    );
  }

  function draw() {
    drawUpdate();
    drawVersions();
    drawHistory();
  }

  // change sends one Engine Room change and draws the answer. A refusal shows the server's reason.
  async function change(path, method, done) {
    notice.replaceChildren();
    const outcome = await api.request(path, { method, body: { confirmed: true, token: snapshot?.token ?? "" } });
    if (!mounted) return;
    if (!outcome.ok) {
      const refused = outcome.status === 404 || outcome.status === 409;
      const state = refused
        ? stateOf("failure", { message: outcome.body?.error?.message ?? "The change was refused.", correlationId: outcome.body?.correlation_id ?? "" })
        : (fromOutcome(outcome) ?? stateOf("failure", { message: "The change could not be made." }));
      states.render(state, { host: notice });
      return load();
    }
    snapshot = outcome.body;
    draw();
    notice.replaceChildren(h("p", {}, done));
    states.announce(done);
  }

  async function rollback(version) {
    const name = label(version.id);
    const yes = await confirm.open({
      title: `Roll back to ${name}?`,
      message: `Every download from now on runs ${name}. Downloads already running finish with the version they started with.`,
      confirmLabel: "Roll back",
      cancelLabel: "Cancel",
    });
    if (yes) await change(`${ENGINE_PATH}/versions/${encodeURIComponent(version.id)}/rollback`, "POST", `${name} runs now.`);
  }

  async function pin(version) {
    const name = label(version.id);
    const yes = await confirm.open({
      title: `Pin ${name}?`,
      message: `${name} runs and stays: it is never removed, and self-update does not replace it until it is unpinned.`,
      confirmLabel: "Pin",
      cancelLabel: "Cancel",
    });
    if (yes) await change(`${ENGINE_PATH}/versions/${encodeURIComponent(version.id)}/pin`, "POST", `${name} is pinned.`);
  }

  async function unpin() {
    const yes = await confirm.open({
      title: "Unpin the downloader?",
      message: "The same version keeps running, but self-update may replace it and it may be removed when newer versions are kept.",
      confirmLabel: "Unpin",
      cancelLabel: "Cancel",
    });
    if (yes) await change(`${ENGINE_PATH}/pin`, "DELETE", "Unpinned. The same version keeps running until a rollback or a self-update.");
  }

  async function load() {
    const mine = ++generation;
    const [engine, config] = await Promise.all([api.request(ENGINE_PATH), api.request("/api/config")]);
    if (!mounted || mine !== generation) return;
    if (!engine.ok) {
      states.render(fromOutcome(engine) ?? stateOf("failure", { message: "The Engine Room could not be loaded." }), { host: status, onAction: (action) => action === "retry" && load() });
      return;
    }
    status.replaceChildren();
    snapshot = engine.body;
    draw();
    drawHooks(config.ok ? config.body?.document : null);
  }

  const onVisible = () => document.visibilityState === "visible" && load();
  document.addEventListener("visibilitychange", onVisible);
  states.render(stateOf("loading"), { host: status });
  load();
  return {
    title: "Engine Room",
    heading,
    page,
    unmount() {
      mounted = false;
      generation++;
      confirm.close?.();
      document.removeEventListener("visibilitychange", onVisible);
    },
  };
}
