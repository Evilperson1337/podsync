// The one place the new interface reads the list of feeds (GET /api/v1/library), and the short
// cache other screens use for a feed's title. The Library's every load refreshes the cache, so a
// title another screen shows is never older than the Library's last look.

export const LIBRARY_PATH = "/api/v1/library";

/** How long a loaded list answers title lookups before it is read again. */
export const TITLE_TTL_MS = 60_000;

/**
 * @typedef {object} LibraryFeed as GET /api/v1/library returns it (docs/admin.md)
 * @property {string} id
 * @property {string} title the configured title, else the source's, else the ID
 * @property {string} [author]
 * @property {string} [category]
 * @property {string} url the source address
 * @property {string} [provider]
 * @property {string} format
 * @property {string} schedule
 * @property {string} [last_success_at]
 * @property {string} [last_failure_at]
 * @property {string} [last_failure]
 * @property {Record<string, number>} episodes
 * @property {string} [artwork_url]
 * @property {boolean} [retired]
 * @property {boolean} [paused]
 * @property {boolean} [archived]
 * @property {boolean} [unpublished]
 */

/**
 * createFeeds reads feeds through api.js.
 * @param {{api: {request: Function}, now?: () => number}} options
 */
export function createFeeds({ api, now = Date.now }) {
  let cached = null; // { at, titles: Map<id, title> }
  let pending = null;

  /**
   * load reads the list and returns the outcome, for the caller to report through fromOutcome. A
   * successful read replaces the title cache.
   */
  async function load() {
    const outcome = await api.request(LIBRARY_PATH);
    if (outcome.ok && Array.isArray(outcome.body?.feeds)) {
      cached = { at: now(), titles: new Map(outcome.body.feeds.map((feed) => [feed.id, feed.title || feed.id])) };
    }
    return outcome;
  }

  /**
   * title is a feed's title, or its ID when the title cannot be had: a lookup never fails.
   * @param {string} feedId
   * @returns {Promise<string>}
   */
  async function title(feedId) {
    if (!cached || now() - cached.at > TITLE_TTL_MS) {
      pending ??= load().finally(() => (pending = null));
      await pending;
    }
    return cached?.titles.get(feedId) ?? feedId;
  }

  return { load, title };
}
