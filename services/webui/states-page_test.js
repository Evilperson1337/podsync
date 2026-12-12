import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { statesPage, EXAMPLES } from "./states-page.js";
import { STATES, stateOf } from "./states.js";
import { test, beforeEach, afterEach } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

// The page must never reach the API.
const realFetch = globalThis.fetch;
beforeEach(() => {
  globalThis.fetch = () => assert.fail("the Shared states page called the API");
});
afterEach(() => {
  globalThis.fetch = realFetch;
});

function setup() {
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/states", search: "" } });
  const view = statesPage({ states });
  shell.stage.append(view.page);
  return { shell, view };
}

test("every example is a valid state value", () => {
  assert.deepEqual(Object.keys(EXAMPLES).sort(), Object.keys(STATES).sort());
  for (const [kind, fields] of Object.entries(EXAMPLES)) assert.doesNotThrow(() => stateOf(kind, fields), kind);
});

test("all 16 states are reachable and each draws from the contract, labelled as an example", () => {
  const { shell, view } = setup();
  assert.equal(view.title, "Shared states");
  const buttons = shell.stage.querySelectorAll("[data-state-key]");
  assert.equal(buttons.length, 16);
  for (const button of buttons) {
    const kind = button.getAttribute("data-state-key");
    button.click();
    assert.equal(button.getAttribute("aria-pressed"), "true", kind);
    const example = shell.stage.querySelector(".ps-states-example");
    assert.ok(example.textContent.startsWith(`Example: ${STATES[kind].title}`), kind);
    assert.ok(example.textContent.includes(STATES[kind].api), `${kind} shows its contract`);
    const drawn = STATES[kind].placement === "inline" ? shell.stage.querySelector(`.ps-states-preview [data-state="${kind}"]`) : null;
    if (STATES[kind].placement === "inline") assert.ok(drawn, `${kind} draws in the example area`);
    shell.querySelector("ps-confirm")?.close();
  }
});

test("an example's action is reported on the page and sends nothing", () => {
  const { shell } = setup();
  shell.stage.querySelector('[data-state-key="failure"]').click();
  shell.stage.querySelectorAll("button").find((b) => b.textContent === "Try again").click();
  assert.equal(shell.stage.querySelector(".ps-states-said").textContent, "Example action “retry”. Nothing was sent.");
});

test("choosing another state removes the previous example's banner", () => {
  const { shell } = setup();
  shell.stage.querySelector('[data-state-key="offline"]').click();
  assert.ok(shell.notices.querySelector('[data-state="offline"]'));
  shell.stage.querySelector('[data-state-key="degraded"]').click();
  assert.equal(shell.notices.querySelector('[data-state="offline"]'), null);
  assert.ok(shell.notices.querySelector('[data-state="degraded"]'));
});
