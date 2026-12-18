// Where the way back from a page leads: the list above it, as the user left it. The Library's
// filters and each podcast's episode filters are kept for the tab (sessionStorage), so the back link
// from a podcast lands on the filtered Library, and the one from an episode on the filtered podcast,
// after a reload too. Filters are not sensitive and not a draft. Signing out forgets them.
import { href } from "./routes.js";

const LIBRARY = "podsync.library-search";
const FEED = "podsync.feed-search:";

/**
 * createBackLinks keeps list filters in storage. Storage that refuses (private modes, quotas) is
 * not an error: the way back then opens the list unfiltered.
 * @param {Pick<Storage, "getItem" | "setItem" | "removeItem"> & {length: number, key: (i: number) => string | null}} [storage]
 */
export function createBackLinks(storage = globalThis.sessionStorage) {
  const keyOf = (route, params) => (route === "library" ? LIBRARY : route === "feed" ? FEED + params.feedId : null);

  function recall(key) {
    try {
      const search = storage.getItem(key) ?? "";
      return search.startsWith("?") ? search : "";
    } catch {
      return "";
    }
  }

  return {
    /**
     * keep remembers the query string a list was shown with. Other routes keep nothing.
     * @param {string} route the route's name
     * @param {Record<string, string>} params
     * @param {string} search
     */
    keep(route, params, search) {
      const key = keyOf(route, params);
      if (!key) return;
      try {
        storage.setItem(key, search);
      } catch {
        // Refused: the way back opens the list unfiltered.
      }
    },
    /** The Library's address with the filters it was left with. */
    library: () => href("library") + recall(LIBRARY),
    /** A podcast's address with the episode filters it was left with. */
    feed: (feedId) => href("feed", { feedId }) + recall(FEED + feedId),
    /** forget drops every kept filter. */
    forget() {
      try {
        const keys = Array.from({ length: storage.length }, (_, i) => storage.key(i));
        for (const key of keys) if (key === LIBRARY || key?.startsWith(FEED)) storage.removeItem(key);
      } catch {
        // Nothing was kept.
      }
    },
  };
}
