// Saving to the configuration file through the configuration API, as Add feed and Feed
// configuration do until feeds move into the management store (P4-7): GET /api/schema and
// GET /api/config to start, POST /api/config/validate to check, PUT /api/config with the revision
// the edit is based on. A 409 means the file changed since; a 422 carries validation issues.
//
// What the two pages share: loading both documents, the states a failed save and a conflict
// render, and the side-by-side comparison of a draft with the newer file.
import { h } from "./components/base.js";
import { fromOutcome, stateOf } from "./states.js";

export const SCHEMA_PATH = "/api/schema";
export const CONFIG_PATH = "/api/config";
export const VALIDATE_PATH = "/api/config/validate";

// A revision is a content hash; its first characters are enough to tell two apart.
export const short = (revision) => String(revision ?? "").slice(0, 12);

const unreachable = () => stateOf("failure", { message: "Podsync could not be reached.", retryable: true });

/**
 * loadConfiguration asks for the schema and the configuration file together. It gives both, or
 * the state to render instead: null after a 401, since the shell ends the session.
 * @param {{request: Function}} api
 * @param {string} refused what the page cannot do when the server has no configuration API
 * @returns {Promise<{schema: any, snapshot: any} | {state: object | null}>}
 */
export async function loadConfiguration(api, refused) {
  const [schema, config] = await Promise.all([api.request(SCHEMA_PATH), api.request(CONFIG_PATH)]);
  for (const outcome of [schema, config]) {
    if (outcome.status === 401) return { state: null };
    let state;
    if (outcome.status === 0) state = unreachable();
    else if (outcome === config && outcome.status === 404) {
      state = stateOf("failure", { message: `This server does not let the interface change its configuration, so ${refused}.` });
    } else state = fromOutcome(outcome);
    if (state) return { state };
  }
  return { schema: schema.body, snapshot: config.body ?? {} };
}

/**
 * latestConfiguration reads the file again, for a comparison after a 409.
 * @param {{request: Function}} api
 * @returns {Promise<{snapshot: any} | {state: object | null}>}
 */
export async function latestConfiguration(api) {
  const outcome = await api.request(CONFIG_PATH);
  if (outcome.status === 401) return { state: null };
  const state = outcome.status === 0 ? unreachable() : fromOutcome(outcome);
  return state ? { state } : { snapshot: outcome.body ?? {} };
}

/**
 * saveFailure is the state of a save that failed for a reason other than 401, 409 or 422. It is
 * always retryable: a save names the revision it builds on, so sending it again cannot overwrite.
 * @param {{status: number}} outcome
 * @param {string} intact what is still there, said after the reason
 */
export function saveFailure(outcome, intact) {
  if (outcome.status === 0) return stateOf("failure", { message: "Podsync could not be reached.", intact, retryable: true });
  const state = fromOutcome(outcome);
  if (state?.kind !== "failure") return state;
  return stateOf("failure", { message: state.message, correlationId: state.correlationId || undefined, intact, retryable: true });
}

/**
 * conflictState is the conflict a 409 renders, with short revisions.
 * @param {object} outcome
 * @param {string} baseRevision
 */
export function conflictState(outcome, baseRevision) {
  const state = fromOutcome(outcome, { baseRevision });
  return state.kind === "conflict" ? stateOf("conflict", { serverRevision: short(state.serverRevision) || "unknown", baseRevision: short(state.baseRevision) }) : state;
}

/**
 * comparison shows the unsaved draft and the newer file side by side, each labelled, with the one
 * action that puts the draft on top of the newer file. Nothing is overwritten until the user saves.
 * @param {{title: string, lines: string[]}} draft
 * @param {{title: string, lines: string[]}} server
 * @param {{label: string, onClick: Function}} action
 */
export function comparison(draft, server, action) {
  const column = ({ title, lines }) => h("div", { class: "ps-config-side" }, h("h3", {}, title), h("ul", {}, lines.filter(Boolean).map((line) => h("li", {}, line))));
  return h(
    "section",
    { class: "ps-config-comparison", "aria-label": "Your draft and the newer configuration" },
    column(draft),
    column(server),
    h("div", { class: "ps-state-actions" }, h("button", { type: "button", class: "ps-primary", onclick: action.onClick }, action.label)),
  );
}
