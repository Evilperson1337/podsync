// The Shared states page (/app/states): every shared state, drawn by the central renderer from
// example values, next to its contract. Nothing here calls the API.
import { h } from "./components/base.js";
import { GROUPS, STATES, stateOf } from "./states.js";

// One example value per state. Every value is labelled as an example where it shows.
export const EXAMPLES = {
  loading: { label: "library" },
  empty: { heading: "No podcasts yet", message: "Example: start by adding a source to your podcast library.", action: "Add a feed" },
  search: { query: "unmatched title (example)" },
  offline: { lastConnected: "10:42 (example)" },
  degraded: { capabilities: ["SponsorBlock (example)"] },
  auth: {},
  permission: { message: "Example: your listener account cannot manage server configuration." },
  maintenance: { retryAfter: 60 },
  dirty: { message: "Example: your feed settings have changed." },
  conflict: { baseRevision: "12 (example)", serverRevision: "13 (example)" },
  progress: { operationId: "example-verification", label: "Media verification (example)", status: "running", progress: 40 },
  destructive: { action: "Remove stored media", impact: "Example: one episode, 86 MB. Episode history is kept." },
  success: { message: "Example: feed settings saved." },
  failure: {
    message: "Example: storage write failed.",
    correlationId: "example-1042",
    retryable: true,
    intact: "The previous RSS document remains available.",
  },
  combined: {},
  offlinejob: { operationId: "example-verification", label: "Media verification (example)", progress: 40 },
};

// Where a state appears, in words, for the states that do not draw in the example area.
const ELSEWHERE = {
  banner: "This state appears as a banner above the workspace.",
  toast: "This state appears as a toast at the bottom of the window.",
  operation: "This state appears in the operation center above the workspace.",
  dialog: "This state asks a question in a dialog.",
};

// The keys of the notice area that examples may have left behind.
const NOTICE_KEYS = ["offline", "degraded", "maintenance", "offlinejob", "toast", "operations"];

/**
 * statesPage builds the page. states is the shell's state view.
 * @param {{states: ReturnType<typeof import("./state-view.js").createStateView>}} options
 */
export function statesPage({ states }) {
  const title = "Shared states";
  const heading = h("h1", { tabindex: "-1" }, title);
  const preview = h("div", { class: "ps-states-preview" });
  const previewHeading = h("h2", {});
  const where = h("p", { class: "ps-muted" });
  const said = h("p", { class: "ps-states-said" });
  const contract = h("dl", { class: "ps-page-facts" });
  const buttons = new Map();

  function show(kind) {
    const spec = STATES[kind];
    for (const [key, b] of buttons) b.setAttribute("aria-pressed", String(key === kind));
    for (const key of NOTICE_KEYS) states.clear(key);
    previewHeading.textContent = `Example: ${spec.title}`;
    said.textContent = "";
    contract.replaceChildren(
      ...[
        ["Group", spec.group],
        ["Purpose", spec.purpose],
        ["Rule", spec.rule],
        ["Accessibility", spec.accessibility],
        ["API", spec.api],
      ].flatMap(([term, text]) => [h("dt", {}, term), h("dd", {}, text)]),
    );
    const onAction = (action) => {
      said.textContent = `Example action “${action}”. Nothing was sent.`;
    };
    const inline = spec.placement === "inline";
    where.textContent = inline ? "" : ELSEWHERE[spec.placement];
    preview.replaceChildren();
    preview.hidden = !inline;
    const { answer } = states.render(stateOf(kind, EXAMPLES[kind]), { host: preview, onAction });
    answer?.then((yes) => {
      said.textContent = `Example answer: ${yes ? "confirmed" : "cancelled"}. Nothing was sent.`;
    });
  }

  const catalog = Object.entries(GROUPS).map(([group, kinds]) =>
    h(
      "div",
      { class: "ps-states-group" },
      h("h2", {}, group),
      h(
        "ul",
        {},
        kinds.map((kind) => {
          const b = h("button", { type: "button", "data-state-key": kind, "aria-pressed": "false", onclick: () => show(kind) }, STATES[kind].title);
          buttons.set(kind, b);
          return h("li", {}, b);
        }),
      ),
    ),
  );

  const page = h(
    "div",
    { class: "ps-page ps-states" },
    heading,
    h("p", {}, "Each of the 16 shared states, drawn by the central renderer from example values. Nothing on this page calls the API."),
    h("nav", { class: "ps-states-catalog", "aria-label": "Shared states" }, catalog),
    h("section", { class: "ps-states-example", "aria-label": "Example" }, previewHeading, where, preview, said, h("h3", {}, "Contract"), contract),
  );
  previewHeading.textContent = "Choose a state to see its example.";
  preview.hidden = true;
  return { title, heading, page };
}
