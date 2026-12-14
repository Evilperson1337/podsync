// The new interface's entry point: finds out who is signed in, builds the shell around them, and
// hands the stage to the router. Workspaces follow docs/ui/workspaces.md; those not built yet are
// placeholders until their own ticket (P4-6).
//
// States are drawn by the central renderer (state-view.js), never here. When any request answers
// 401 the session ends: protected content is cleared, the expired-session state takes the stage,
// and drafts are held out of sight until the same account signs in again.
import { h } from "./components/base.js";
import "./components/app-shell.js";
import "./components/section-nav.js";
import "./components/account-menu.js";
import "./components/empty-state.js";
import "./components/player.js";
import { firstPath, href, navFor, section } from "./routes.js";
import { createRouter } from "./router.js";
import { createDrafts } from "./drafts.js";
import { createApi } from "./api.js";
import { fromOutcome, stateOf } from "./states.js";
import { createStateView } from "./state-view.js";
import { statesPage } from "./states-page.js";
import { createOperations } from "./operations.js";
import { createPlayback } from "./playback.js";
import { createFeeds } from "./feeds.js";
import { mountLibrary } from "./library.js";
import { mountPodcast } from "./podcast.js";
import { mountEpisode } from "./episode.js";
import { mountAddFeed } from "./add-feed.js";
import { mountFeedConfig } from "./feed-config.js";
import { mountSetup } from "./setup.js";
import { mountStudio } from "./studio.js";
import { mountLedger } from "./ledger.js";
import { mountMediaArchive } from "./media-archive.js";
import { mountEngineRoom } from "./engine-room.js";
import { mountSignalDesk } from "./signal-desk.js";
import { mountSunsetDesk } from "./sunset-desk.js";
import { mountRecoveryVault } from "./recovery-vault.js";
import { mountPublicationInspector } from "./publication-inspector.js";
import { mountMetadataReview } from "./metadata-review.js";
import { mountAccount, signOut as endSession } from "./account.js";
import { createBackLinks } from "./back-links.js";

const SIGN_IN = "/login.html";
const ROLE_LABELS = { administrator: "Administrator", listener: "Listener" };
const PARAM_LABELS = { feedId: "Feed ID", episodeId: "Episode ID" };

const shell = document.querySelector("ps-app-shell");
const states = createStateView({ shell });
const drafts = createDrafts();
const api = createApi({ onUnauthorized: () => expire() });
const operations = createOperations({ api, view: states });
const feeds = createFeeds({ api });
const backLinks = createBackLinks();

// The one player, made once in the shell's player region, which navigation never touches.
const player = h("ps-player");
shell.player.append(player);
const playback = createPlayback({ player, api, view: states });
// Close hides the player and the button with it, so focus goes back to the page.
player.addEventListener("ps-close", () => shell.stage.focus());

// The signed-in session: who, and the router showing their workspaces. null when signed out.
let session = null;

async function main() {
  states.render(stateOf("loading"));
  const outcome = await api.request("/api/me");
  if (outcome.status === 401) {
    // Not signed in when the page loads: go to sign-in once, and come back here afterwards.
    window.location.assign(`${SIGN_IN}?next=${encodeURIComponent(window.location.pathname + window.location.search)}`);
    return;
  }
  // With nothing loaded yet there is no stale data to keep showing, so a lost connection is a
  // failure here rather than the offline banner.
  const state = outcome.status === 0 ? stateOf("failure", { message: "Podsync could not be reached.", retryable: true }) : fromOutcome(outcome);
  if (state) {
    states.render(state, { onAction: () => window.location.reload() });
    return;
  }
  build(outcome.body);
}

function build(me) {
  session?.router.stop();
  drafts.signIn(me.user);

  const menu = h("ps-account-menu", { name: me.user, "user-role": ROLE_LABELS[me.role] ?? me.role });
  menu.addEventListener("ps-sign-out", signOut);
  shell.topBar.replaceChildren(menu);

  const nav = h("ps-section-nav", { label: "Sections" });
  nav.items = navFor(me.role, { setup: me.setup });
  shell.sidebar.replaceChildren(nav);

  // While first-run setup is pending, an administrator opening the Library starts at setup.
  const first = firstPath(me, window.location.pathname);
  if (first) window.history.replaceState(null, "", first);

  const router = createRouter({
    role: me.role,
    drafts,
    render: (state) => {
      // The placeholder workspaces request nothing, so the shell confirms the session on every
      // route: a 401 ends it through onUnauthorized. Workspaces that load data (P4-6) make this
      // check redundant.
      api.request("/api/me");
      nav.current = state.route ? section(state.route) : "";
      nav.page = state.route?.title ?? "Page not found";
      shell.stage.scrollTop = 0;
      if (state.status === "denied") {
        document.title = `Permission denied · Podsync`;
        const message = `Your account cannot use ${state.route.title}. Signing in again will not change this.`;
        return states.render(stateOf("permission", { message }));
      }
      const view = viewFor(state, router);
      document.title = `${view.title} · Podsync`;
      shell.stage.replaceChildren(view.page);
      return { heading: view.heading, draft: view.draft, unmount: view.unmount, canLeave: view.canLeave, update: view.update };
    },
  });
  session = { me, router };
  router.start();
  operations.restore(me.user);
}

// expire ends the session after a 401: the current draft goes to the policy, everything protected
// is cleared, and the expired-session state takes the stage with focus on sign-in. It never
// redirects by itself. ps-session-expired on document tells anything else holding protected
// presentation (the player, playback.js) to stop and clear.
function expire() {
  if (!session) return;
  session.router.stop();
  session = null;
  operations.stop();
  drafts.expire();
  shell.topBar.replaceChildren();
  shell.sidebar.replaceChildren();
  document.title = "Session expired · Podsync";
  states.render(stateOf(drafts.held() ? "combined" : "auth"), { onAction: resume });
  document.dispatchEvent(new CustomEvent("ps-session-expired"));
}

// resume picks the session up again after the user signed in, here or in another tab. The same
// account gets its drafts back; another account gets none (drafts.js).
async function resume() {
  const outcome = await api.request("/api/me");
  if (outcome.ok && outcome.body) {
    build(outcome.body);
    states.announce(`Signed in as ${outcome.body.user}.`);
  } else if (outcome.status === 401) {
    states.announce("Still signed out. Sign in, then choose Continue.");
  } else {
    states.announce("Podsync could not be reached. Try again.");
  }
}

// viewFor draws a route's workspace, or the placeholder for one not built yet: the workspace's
// title and the IDs it was opened with, or the reason there is nothing to show. A view is
// {title, heading, page, draft?, unmount?} (docs/ui/workspaces.md).
function viewFor({ status, route, params, path, draft }, router) {
  if (status === "not-found") {
    return page("Page not found", null, "There is nothing at this address in Podsync.", router);
  }
  if (route.name === "states") return statesPage({ states });
  const search = new URL(path, window.location.origin).search;
  const { role } = session.me;
  // A list keeps its filters, so the way back to it from a page below lands on it as it was left.
  const keep = (filters) => {
    backLinks.keep(route.name, params, filters);
    router.replace(filters);
  };
  backLinks.keep(route.name, params, search);
  const library = backLinks.library();
  if (route.name === "library") {
    return mountLibrary({ api, states, operations, feeds, role, search, replace: keep, navigate: router.navigate });
  }
  if (route.name === "feed") {
    return mountPodcast({ api, states, operations, feeds, playback, role, params, search, replace: keep, navigate: router.navigate, back: library });
  }
  if (route.name === "episode") {
    const back = backLinks.feed(params.feedId);
    return mountEpisode({ api, states, operations, feeds, playback, role, params, navigate: router.navigate, back, library });
  }
  if (route.name === "add-feed") {
    return mountAddFeed({ api, states, operations, feeds, role, search, draft, push: router.push, replace: router.replace, navigate: router.navigate });
  }
  if (route.name === "setup") {
    return mountSetup({ api, states, role, me: session.me, search, draft, push: router.push, replace: router.replace, navigate: router.navigate });
  }
  if (route.name === "account") {
    return mountAccount({ api, states, role, signOut });
  }
  if (route.name === "publishing" || route.name === "publishing-feed") {
    return mountStudio({ api, states, operations, feeds, playback, role, params, navigate: router.navigate });
  }
  if (route.name.startsWith("metadata-review")) {
    return mountMetadataReview({ api, states, feeds, params, search });
  }
  if (route.name === "ledger" || route.name === "ledger-feed") {
    return mountLedger({ api, states, feeds, params, search, replace: router.replace });
  }
  if (route.name === "media-archive") {
    return mountMediaArchive({ api, states, feeds, operations, search, replace: router.replace });
  }
  if (route.name === "signal-desk") {
    return mountSignalDesk({ api, states });
  }
  if (route.name === "sunset-desk") {
    return mountSunsetDesk({ api, states, search, replace: router.replace });
  }
  if (route.name === "engine-room") {
    return mountEngineRoom({ api, states });
  }
  if (route.name === "recovery-vault") {
    return mountRecoveryVault({ api, states, operations, search, replace: router.replace });
  }
  if (route.name.startsWith("publication-")) {
    return mountPublicationInspector({ api, states, feeds, params, kind: route.name === "publication-opml" ? "opml" : "rss", search, replace: router.replace });
  }
  if (route.name === "feed-settings") {
    const back = backLinks.feed(params.feedId);
    return mountFeedConfig({ api, states, feeds, role, params, search, draft, replace: router.replace, navigate: router.navigate, back });
  }
  const facts = Object.entries(params).map(([name, value]) => [h("dt", {}, PARAM_LABELS[name] ?? name), h("dd", {}, value)]);
  return page(route.title, facts.length > 0 && h("dl", { class: "ps-page-facts" }, facts), null, router);
}

function page(title, facts, problem, router) {
  const heading = h("h1", { tabindex: "-1" }, title);
  const note = problem
    ? h("ps-empty-state", { heading: "Nothing to show", message: problem, action: "Go to the Library", "onps-action": () => router.navigate(href("library")) })
    : h("ps-empty-state", { heading: "Coming soon", message: `The ${title} workspace arrives in a later update.` });
  return { title, heading, page: h("div", { class: "ps-page" }, heading, facts, note) };
}

// signOut is the account menu's and the Account page's: playback stops before the session ends.
function signOut() {
  return endSession({ api, playback, forget: () => backLinks.forget(), assign: (url) => window.location.assign(url) });
}

main();
