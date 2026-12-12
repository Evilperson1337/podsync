import { createOperations, nextDelay, stateFor, UNKNOWN_OUTCOME } from "./operations.js";
import { test } from "node:test";
import assert from "node:assert/strict";

// fakeTimers runs timers by hand, in the order they are due.
function fakeTimers() {
  let now = 0;
  let next = 1;
  const pending = new Map();
  return {
    setTimeout(fn, ms) {
      const id = next++;
      pending.set(id, { fn, at: now + ms, ms });
      return id;
    },
    clearTimeout(id) {
      pending.delete(id);
    },
    // fire runs the earliest timer and reports its delay in seconds.
    async fire() {
      const [id, timer] = [...pending].sort((a, b) => a[1].at - b[1].at)[0] ?? [];
      assert.ok(timer, "a poll is scheduled");
      pending.delete(id);
      now = timer.at;
      timer.fn();
      await new Promise((resolve) => setImmediate(resolve));
      return timer.ms / 1000;
    },
    get count() {
      return pending.size;
    },
  };
}

// fakeApi answers each GET with the next queued outcome and records the paths.
function fakeApi() {
  const answers = [];
  const paths = [];
  return {
    paths,
    answer(...outcomes) {
      answers.push(...outcomes);
    },
    async request(path) {
      paths.push(path);
      assert.ok(answers.length, `an answer for ${path}`);
      return answers.shift();
    },
  };
}

const read = (body) => ({ status: 200, method: "GET", ok: true, body, retryAfter: null });
const lost = { status: 0, method: "GET", ok: false, body: null, retryAfter: null };
const missing = { status: 404, method: "GET", ok: false, body: { error: { kind: "not_found", message: "operation not found" }, correlation_id: "c1" }, retryAfter: null };
const unavailable = { status: 503, method: "GET", ok: false, body: { error: { kind: "internal", message: "busy" } }, retryAfter: null };

// fakeView records what the renderer was asked to draw, per operation.
function fakeView() {
  const drawn = new Map();
  const history = [];
  const actions = new Map();
  const cleared = [];
  return {
    drawn,
    history,
    cleared,
    act: (id, action) => actions.get(id)(action),
    render(state, { onAction }) {
      drawn.set(state.operationId, state);
      actions.set(state.operationId, onAction);
      history.push(`${state.operationId} ${state.kind === "offlinejob" ? "offline" : state.status}`);
    },
    removeOperation(id) {
      drawn.delete(id);
    },
    clear(key) {
      cleared.push(key);
    },
  };
}

function fakeStorage(initial = {}) {
  const data = new Map(Object.entries(initial));
  return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v), removeItem: (k) => data.delete(k) };
}

function fakeDocument() {
  const listeners = [];
  return {
    visibilityState: "visible",
    addEventListener: (type, fn) => type === "visibilitychange" && listeners.push(fn),
    set(state) {
      this.visibilityState = state;
      for (const fn of listeners) fn();
    },
  };
}

function setup({ storage = fakeStorage() } = {}) {
  const timers = fakeTimers();
  const api = fakeApi();
  const view = fakeView();
  const visibility = fakeDocument();
  const ops = createOperations({ api, view, timers, visibility, storage });
  return { timers, api, view, visibility, storage, ops };
}

const status = (view, id) => {
  const state = view.drawn.get(id);
  return state.kind === "offlinejob" ? "offline" : state.status;
};

test("nextDelay backs off from 1 second to 10", () => {
  assert.deepEqual([0, 1, 2, 3, 4, 5, 9].map(nextDelay), [1, 2, 4, 8, 10, 10, 10]);
});

test("a tracked operation shows as accepted at once and polls with backoff until it ends", async () => {
  const { timers, api, view, ops } = setup();
  ops.track("op1", "Update show");
  assert.equal(status(view, "op1"), "queued", "a 202 is accepted, not complete");
  assert.equal(api.paths.length, 0);

  api.answer(read({ state: "queued" }), read({ state: "running", progress: null }), read({ state: "running", progress: 0.5 }), read({ state: "running" }), read({ state: "running" }), read({ state: "succeeded", progress: 1 }));
  const delays = [];
  for (let i = 0; i < 6; i++) delays.push(await timers.fire());
  assert.deepEqual(delays, [1, 2, 4, 8, 10, 10]);
  assert.equal(api.paths[0], "/api/v1/operations/op1");
  assert.equal(status(view, "op1"), "succeeded");
  assert.equal(timers.count, 0, "polling stops at a terminal state");
  assert.deepEqual(view.history.slice(0, 4), ["op1 queued", "op1 queued", "op1 running", "op1 running"]);
});

test("progress from the server is shown as a percentage", async () => {
  const { timers, api, view, ops } = setup();
  ops.track("op1", "Scan");
  api.answer(read({ state: "running", progress: 0.25, label: "Scan for signature: show" }));
  await timers.fire();
  const state = view.drawn.get("op1");
  assert.equal(state.progress, 25);
  assert.equal(state.label, "Scan for signature: show", "the server's label wins");
});

test("a transport failure shows unconfirmed, never success, until a read succeeds", async () => {
  const { timers, api, view, ops } = setup();
  ops.track("op1", "Update show");
  api.answer(read({ state: "running", progress: 0.4 }), lost, unavailable, read({ state: "running", progress: 0.6 }));
  await timers.fire();
  await timers.fire();
  assert.equal(status(view, "op1"), "offline");
  assert.equal(view.drawn.get("op1").progress, 40, "the last acknowledged progress is kept");
  await timers.fire();
  assert.equal(status(view, "op1"), "unconfirmed", "a 5xx is not an answer either");
  assert.equal(timers.count, 1, "and polling goes on");
  await timers.fire();
  assert.equal(status(view, "op1"), "running");
  assert.ok(view.cleared.includes("offlinejob"), "the lost-connection banner goes once it is read again");
  assert.ok(!view.history.some((h) => h.endsWith("succeeded")));
});

test("Reconnect and check reads at once", async () => {
  const { timers, api, view, ops } = setup();
  ops.track("op1", "Update show");
  api.answer(lost);
  await timers.fire();
  assert.equal(status(view, "op1"), "offline");
  view.act("op1", "retry");
  api.answer(read({ state: "failed", error: "no network" }));
  assert.equal(await timers.fire(), 0);
  assert.equal(status(view, "op1"), "failed");
});

test("a hidden tab stops polling; visible again shows unconfirmed and reads at once", async () => {
  const { timers, api, view, visibility, ops } = setup();
  ops.track("op1", "Update show");
  api.answer(read({ state: "running" }));
  await timers.fire();
  assert.equal(timers.count, 1);

  visibility.set("hidden");
  assert.equal(timers.count, 0, "no polling while hidden");

  visibility.set("visible");
  assert.equal(status(view, "op1"), "unconfirmed", "what was read before is not vouched for");
  api.answer(read({ state: "running" }), read({ state: "succeeded" }));
  assert.equal(await timers.fire(), 0, "read at once");
  assert.equal(status(view, "op1"), "running");
  assert.equal(await timers.fire(), 1, "backoff starts again");
  assert.equal(status(view, "op1"), "succeeded");
});

test("a poll that answers while hidden does not schedule another", async () => {
  const { timers, api, visibility, ops } = setup();
  ops.track("op1", "Update show");
  let answer;
  api.request = (path) => {
    api.paths.push(path);
    return new Promise((resolve) => (answer = resolve));
  };
  const firing = timers.fire();
  visibility.set("hidden");
  answer(read({ state: "running" }));
  await firing;
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(timers.count, 0);
});

test("a reload restores tracked operations as unconfirmed, then reconciles", async () => {
  const first = setup();
  first.ops.restore("ada");
  first.ops.track("op1", "Update show", { retry: { method: "POST", path: "/api/feeds/show/update" } });
  first.ops.track("op2", "Update news");
  const saved = first.storage.data.get("podsync.operations:ada");
  assert.deepEqual(JSON.parse(saved), [
    { id: "op1", label: "Update show", retry: { method: "POST", path: "/api/feeds/show/update" } },
    { id: "op2", label: "Update news" },
  ], "IDs, labels and safe retries are kept, nothing else");

  const { timers, api, view, ops } = setup({ storage: fakeStorage({ "podsync.operations:ada": saved }) });
  ops.restore("ada");
  assert.equal(status(view, "op1"), "unconfirmed");
  assert.equal(status(view, "op2"), "unconfirmed");
  api.answer(read({ state: "succeeded" }), read({ state: "running" }));
  assert.equal(await timers.fire(), 0);
  assert.equal(await timers.fire(), 0);
  assert.equal(status(view, "op1"), "succeeded");
  assert.equal(status(view, "op2"), "running");
});

test("a restored operation keeps its retry, and a stored retry outside the API is dropped", async () => {
  const stored = [
    { id: "op1", label: "Update show", retry: { method: "POST", path: "/api/feeds/show/update" } },
    { id: "op2", label: "Odd", retry: { method: "POST", path: "https://elsewhere.example/x" } },
  ];
  const { timers, api, view, ops } = setup({ storage: fakeStorage({ "podsync.operations:ada": JSON.stringify(stored) }) });
  ops.restore("ada");
  api.answer(read({ state: "failed" }), read({ state: "failed" }));
  await timers.fire();
  await timers.fire();
  assert.equal(view.drawn.get("op1").retryable, true);
  assert.equal(view.drawn.get("op2").retryable, undefined);
});

test("another account does not get the tracked operations", () => {
  const { view, ops } = setup({ storage: fakeStorage({ "podsync.operations:ada": JSON.stringify([{ id: "op1", label: "Update show" }]) }) });
  ops.restore("bob");
  assert.equal(view.drawn.size, 0);
});

test("a 404 means the outcome is unknown: unconfirmed, explained, not polled, dismissible", async () => {
  const { timers, api, view, storage, ops } = setup({ storage: fakeStorage({ "podsync.operations:ada": JSON.stringify([{ id: "op1", label: "Update show" }]) }) });
  ops.restore("ada");
  api.answer(missing);
  await timers.fire();
  const state = view.drawn.get("op1");
  assert.equal(state.status, "unconfirmed");
  assert.equal(state.error, UNKNOWN_OUTCOME);
  assert.equal(timers.count, 0, "nothing more to ask");
  assert.equal(storage.data.has("podsync.operations:ada"), false, "and a reload does not bring it back");

  view.act("op1", "dismiss");
  assert.equal(view.drawn.has("op1"), false);
  assert.deepEqual(ops.list(), []);
});

test("Retry is offered only when the producer said repeating the request is safe", async () => {
  const { timers, api, view, ops } = setup();
  const again = { method: "POST", path: "/api/feeds/show/update" };
  const posts = [];
  ops.track("safe", "Update show", { retry: again });
  ops.track("unsafe", "Apply signature rule");
  api.answer(read({ state: "failed", error: "boom" }), read({ state: "failed", error: "boom" }));
  await timers.fire();
  await timers.fire();
  assert.equal(view.drawn.get("safe").retryable, true);
  assert.equal(view.drawn.get("unsafe").retryable, undefined);

  const request = api.request;
  api.request = async (path, options) => {
    posts.push(`${options?.method} ${path}`);
    return request(path, options);
  };
  view.act("unsafe", "retry");
  assert.ok(view.drawn.has("unsafe"), "Retry does nothing without a safe repeat");
  api.answer({ status: 202, method: "POST", ok: true, body: { queued: true, operation_id: "again" }, retryAfter: null });
  view.act("safe", "retry");
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(posts, ["POST /api/feeds/show/update"]);
  assert.equal(view.drawn.has("safe"), false, "the failed row makes way for the new operation");
  assert.equal(status(view, "again"), "queued");
});

test("a refused retry keeps the failed row and says why", async () => {
  const { timers, api, view, ops } = setup();
  ops.track("op1", "Update show", { retry: { method: "POST", path: "/api/feeds/show/update" } });
  api.answer(read({ state: "failed" }), { status: 404, method: "POST", ok: false, body: { error: { kind: "not_found", message: "feed not found" } }, retryAfter: null });
  await timers.fire();
  view.act("op1", "retry");
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(status(view, "op1"), "failed");
  assert.equal(view.drawn.get("op1").error, "Retry failed: feed not found");
});

test("tracking an operation twice follows it once", () => {
  const { timers, ops } = setup();
  ops.track("op1", "Update show");
  ops.track("op1", "Update show");
  assert.equal(ops.list().length, 1);
  assert.equal(timers.count, 1);
});

test("stop forgets everything and drops polls still in flight", async () => {
  const { timers, api, view, ops } = setup();
  ops.restore("ada");
  ops.track("op1", "Update show");
  let answer;
  api.request = () => new Promise((resolve) => (answer = resolve));
  const firing = timers.fire();
  ops.stop();
  answer(read({ state: "succeeded" }));
  await firing;
  assert.equal(status(view, "op1"), "queued", "nothing is drawn after the session ended");
  assert.equal(timers.count, 0);
});

test("stateFor never turns an unconfirmed or offline operation into success", () => {
  const base = { id: "op1", label: "Update show", progress: 0.5, error: "", offline: false, polling: true, retry: null };
  assert.equal(stateFor({ ...base, state: "failed", retry: { method: "POST", path: "/api/x" } }).retryable, true);
  assert.equal(stateFor({ ...base, state: "unconfirmed" }).status, "unconfirmed");
  assert.equal(stateFor({ ...base, state: "running", offline: true }).kind, "offlinejob");
  assert.equal(stateFor({ ...base, state: "running" }).progress, 50);
});

test("onFinish hears each operation that ends, once, and only while subscribed", async () => {
  const { timers, api, ops } = setup();
  const heard = [];
  const stop = ops.onFinish((op) => heard.push(op));
  ops.track("op1", "Update show");
  ops.track("op2", "Update other");
  api.answer(read({ state: "running" }), read({ state: "running" }), read({ state: "failed", error: "boom" }), lost, read({ state: "succeeded" }));
  for (let i = 0; i < 5; i++) await timers.fire();
  assert.deepEqual(heard, [
    { id: "op1", label: "Update show", state: "failed" },
    { id: "op2", label: "Update other", state: "succeeded" },
  ], "a lost connection is not an end");
  stop();
  ops.track("op3", "Update third");
  api.answer(read({ state: "cancelled" }));
  await timers.fire();
  assert.equal(heard.length, 2);
});
