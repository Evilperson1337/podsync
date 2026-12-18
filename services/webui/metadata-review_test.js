import { mount, reset } from "./components/testing/dom.js";
import "./components/app-shell.js";
import { createStateView } from "./state-view.js";
import { createFeeds } from "./feeds.js";
import { mountMetadataReview, pendingFields } from "./metadata-review.js";
import { beforeEach, test } from "node:test";
import assert from "node:assert/strict";

beforeEach(reset);

const title = { feed_id: "show", episode_id: "ep", field: "title", source_value: "Source title", candidate_value: "RSS title", status: "pending", revision: 1 };
const description = { ...title, field: "description", source_value: "Source description", candidate_value: "RSS description" };
const ok = (body) => ({ status: 200, ok: true, body });
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));
const button = (root, label) => root.querySelectorAll("button").find((item) => item.textContent === label);

function setup({ feed = true, answers = {} } = {}) {
  const paths = {
    "/api/v1/library": ok({ feeds: [{ id: "show", title: "Example Show" }] }),
    "/api/v1/metadata-review": ok({ reviews: [title, description] }),
    "/api/v1/metadata-review/feeds/show": ok({ enabled: true, reviews: [title, description] }),
    ...answers,
  };
  const calls = [];
  const api = { request: async (path, options = {}) => {
    calls.push({ path, ...options });
    const answer = paths[path];
    if (!answer) throw new Error(`unexpected request ${path}`);
    return answer;
  } };
  const shell = mount("ps-app-shell");
  const states = createStateView({ shell, location: { pathname: "/app/metadata-review", search: "" } });
  const view = mountMetadataReview({ api, states, feeds: createFeeds({ api }), params: feed ? { feedId: "show", episodeId: "ep" } : {} });
  shell.stage.append(view.page);
  return { view, calls, page: view.page };
}

test("the queue counts fields and shows each pending field", async () => {
  const { page } = setup({ feed: false });
  await settle();
  assert.match(page.querySelector(".ps-review-queue").textContent, /2 fields awaiting review/);
  assert.equal(page.querySelectorAll(".ps-review-queue li").length, 2);
});

test("approving title sends only title and its revision", async () => {
  const path = "/api/v1/metadata-review/feeds/show/episodes/ep/title";
  const { page, calls } = setup({ answers: { [path]: ok({ status: "approved", revision: 2, published: true }) } });
  await settle();
  assert.equal(page.querySelectorAll(".ps-review-field").length, 2);
  assert.match(page.textContent, /Source description/);
  button(page.querySelectorAll(".ps-review-field")[0], "Approve RSS").click();
  await settle();
  assert.deepEqual(calls.find((call) => call.path === path), { path, method: "PUT", body: { status: "approved", revision: 1 } });
  assert.ok(!calls.some((call) => call.path.endsWith("/description") && call.method === "PUT"));
});

test("a stale decision refreshes the queue and shows the conflict", async () => {
  const path = "/api/v1/metadata-review/feeds/show/episodes/ep/title";
  const conflict = { status: 409, ok: false, body: { error: { kind: "conflict", message: "The proposed value changed.", current_revision: "2" } } };
  const { page, calls } = setup({ answers: { [path]: conflict } });
  await settle();
  button(page.querySelectorAll(".ps-review-field")[0], "Approve RSS").click();
  await settle();
  assert.equal(calls.filter((call) => call.path === "/api/v1/metadata-review").length, 2);
  assert.match(page.textContent, /proposed value changed/i);
});

test("review is off by default and can be enabled for one feed", async () => {
  const path = "/api/v1/metadata-review/feeds/show";
  const { page, calls } = setup({ answers: { [path]: ok({ enabled: false, reviews: [] }) } });
  await settle();
  assert.match(page.textContent, /RSS metadata applies automatically/);
  button(page, "Enable review").click();
  await settle();
  assert.deepEqual(calls.find((call) => call.path === path && call.method === "PUT"), { path, method: "PUT", body: { enabled: true } });
});

test("pendingFields filters resolved fields", () => {
  assert.deepEqual(pendingFields([{ status: "approved" }, { status: "pending" }, { status: "rejected" }]), [{ status: "pending" }]);
});
