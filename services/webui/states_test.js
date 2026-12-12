import { GROUPS, STATES, fromOutcome, stateOf } from "./states.js";
import { test } from "node:test";
import assert from "node:assert/strict";

const KINDS = [
  "loading", "empty", "search", "offline", "degraded", "auth", "permission", "maintenance",
  "dirty", "conflict", "progress", "destructive", "success", "failure", "combined", "offlinejob",
];

test("the contract covers the 16 handoff states in the handoff's groups", () => {
  assert.deepEqual(Object.keys(STATES).sort(), [...KINDS].sort());
  assert.deepEqual(GROUPS, {
    "Waiting & discovery": ["loading", "empty", "search"],
    "Connection & access": ["offline", "degraded", "auth", "permission", "maintenance"],
    "Changes & recovery": ["dirty", "conflict", "progress", "destructive", "success", "failure"],
    "Combined conditions": ["combined", "offlinejob"],
  });
  for (const kind of KINDS) {
    const spec = STATES[kind];
    for (const field of ["title", "headline", "purpose", "rule", "accessibility", "api"]) {
      assert.ok(spec[field], `${kind} has ${field}`);
    }
  }
  assert.ok(Object.isFrozen(STATES) && Object.isFrozen(STATES.auth));
});

test("the behaviour flags say what the shell must do", () => {
  const where = (flag) => KINDS.filter((kind) => STATES[kind][flag]);
  assert.deepEqual(where("hidesProtected"), ["auth", "permission", "combined"]);
  assert.deepEqual(where("endsSession"), ["auth", "combined"]);
  assert.deepEqual(where("stale"), ["offline", "offlinejob"], "only a lost connection makes data stale");
  assert.equal(STATES.permission.retry, false, "a retry never grants access");
  assert.equal(STATES.loading.placement, "inline");
  assert.equal(STATES.success.placement, "toast");
  for (const kind of ["offline", "degraded", "maintenance"]) assert.equal(STATES[kind].placement, "banner", kind);
  for (const kind of ["dirty", "destructive"]) assert.equal(STATES[kind].placement, "dialog", kind);
});

test("stateOf builds a frozen value with only the fields given", () => {
  const state = stateOf("failure", { message: "Storage write failed.", correlationId: "abc", retryable: true, intact: undefined });
  assert.deepEqual(state, { kind: "failure", message: "Storage write failed.", correlationId: "abc", retryable: true });
  assert.ok(Object.isFrozen(state));
  assert.deepEqual(stateOf("auth"), { kind: "auth" });
  assert.deepEqual(stateOf("progress", { operationId: null }), { kind: "progress", operationId: null });
});

test("stateOf refuses what the contract does not describe", () => {
  const refused = [
    ["nope", {}],
    ["toString", {}],
    ["search", {}],
    ["failure", { correlationId: "x" }],
    ["degraded", { capabilities: [] }],
    ["degraded", { capabilities: "sponsorblock" }],
    ["conflict", { serverRevision: 13 }],
    ["maintenance", { retryAfter: -1 }],
    ["progress", { operationId: "op", progress: 140 }],
    ["auth", { draft: "secret" }],
    ["success", { message: "" }],
  ];
  for (const [kind, fields] of refused) {
    assert.throws(() => stateOf(kind, fields), TypeError, `${kind} ${JSON.stringify(fields)}`);
  }
});

// The rows of the handoff's api table, one outcome each.
test("fromOutcome follows the handoff's api table", () => {
  const apiError = (kind, message, extra = {}) => ({ error: { kind, message, ...extra }, correlation_id: "c-1" });
  const rows = [
    ["200 with data is ready", { status: 200, body: [{ id: "a" }] }, {}, null],
    ["200 that is not a collection is ready", { status: 200, body: { user: "x" } }, {}, null],
    ["200 with an empty collection", { status: 200, body: [] }, {}, { kind: "empty" }],
    ["the collection is picked by the caller", { status: 200, body: { feeds: [] } }, { items: (b) => b.feeds }, { kind: "empty" }],
    ["200 with zero matches keeps the query", { status: 200, body: [] }, { query: "science" }, { kind: "search", query: "science" }],
    ["transport failure", { status: 0 }, {}, { kind: "offline" }],
    [
      "transport failure with a job keeps its last acknowledged progress",
      { status: 0 },
      { job: { operationId: "op-1", label: "Media verification", progress: 40 } },
      { kind: "offlinejob", operationId: "op-1", label: "Media verification", progress: 40 },
    ],
    ["401", { status: 401, body: apiError("unauthenticated", "sign in") }, {}, { kind: "auth" }],
    ["401 with a draft held", { status: 401 }, { draftHeld: true }, { kind: "combined" }],
    ["403", { status: 403, body: apiError("forbidden", "no") }, {}, { kind: "permission" }],
    ["503 maintenance with Retry-After", { status: 503, body: apiError("unavailable", "m", { maintenance: true }), retryAfter: 60 }, {}, { kind: "maintenance", retryAfter: 60 }],
    ["503 maintenance without timing", { status: 503, body: apiError("unavailable", "m", { maintenance: true }) }, {}, { kind: "maintenance" }],
    [
      "409 keeps both revisions",
      { status: 409, body: apiError("conflict", "changed", { current_revision: "13" }) },
      { baseRevision: "12" },
      { kind: "conflict", serverRevision: "13", baseRevision: "12" },
    ],
    ["412", { status: 412, method: "PATCH", body: apiError("precondition_failed", "changed", { current_revision: "r9" }) }, {}, { kind: "conflict", serverRevision: "r9" }],
    ["202 is accepted, not complete", { status: 202, method: "POST", body: { id: "job-3", operation_id: "op-7" } }, {}, { kind: "progress", operationId: "op-7", status: "queued" }],
    ["202 without an operation id", { status: 202, method: "POST", body: { queued: true } }, {}, { kind: "progress", operationId: null, status: "queued" }],
    [
      "a typed failure carries its message and correlation id",
      { status: 500, body: apiError("internal", "Storage write failed.") },
      {},
      { kind: "failure", message: "Storage write failed.", correlationId: "c-1", retryable: true },
    ],
    [
      "a failed write is not offered as a retry",
      { status: 500, method: "POST", body: apiError("internal", "Storage write failed.") },
      {},
      { kind: "failure", message: "Storage write failed.", correlationId: "c-1", retryable: false },
    ],
    [
      "503 that is not maintenance is a retryable failure",
      { status: 503, body: apiError("unavailable", "Busy.") },
      {},
      { kind: "failure", message: "Busy.", correlationId: "c-1", retryable: true },
    ],
    ["422 is not retryable", { status: 422, method: "PUT", body: apiError("invalid", "Check the URL.") }, {}, { kind: "failure", message: "Check the URL.", correlationId: "c-1", retryable: false }],
    ["an error without a typed body", { status: 502, body: null }, {}, { kind: "failure", message: "Something went wrong.", correlationId: "", retryable: true }],
    [
      "a configuration API conflict names the revision it carries",
      { status: 409, method: "PUT", body: { error: "the configuration file was changed since it was loaded", current: { version: "f00d" } } },
      { baseRevision: "beef" },
      { kind: "conflict", serverRevision: "f00d", baseRevision: "beef" },
    ],
    [
      "a configuration API error carries its text",
      { status: 500, method: "PUT", body: { error: "failed to back up the configuration file" } },
      {},
      { kind: "failure", message: "failed to back up the configuration file", correlationId: "", retryable: false },
    ],
  ];
  for (const [name, outcome, context, want] of rows) {
    assert.deepEqual(fromOutcome(outcome, context), want, name);
  }
});

test("a 401 takes precedence over everything the caller knows", () => {
  const context = { query: "science", job: { operationId: "op-1" }, baseRevision: "12" };
  assert.deepEqual(fromOutcome({ status: 401, body: [] }, context), { kind: "auth" });
  assert.deepEqual(fromOutcome({ status: 401 }, { ...context, draftHeld: true }), { kind: "combined" });
});

test("a lost connection is never success", () => {
  for (const method of ["GET", "POST", "PATCH", "DELETE"]) {
    const state = fromOutcome({ status: 0, method });
    assert.equal(state.kind, "offline");
    assert.equal(STATES[state.kind].stale, true);
  }
});
