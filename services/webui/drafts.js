// The draft policy: which unsaved edits the app keeps while a user moves around, and for whom.
//
// - Drafts live in memory for the life of the page. They are never stored.
// - A view offers a draft as {eligible: true, sensitive: false, value}. Anything else is dropped.
// - A value with a key that names a secret (password, secret, token, key, cookie, credential, at
//   any depth) is refused even when it is declared non-sensitive.
// - Drafts belong to the signed-in account. When the session expires they are kept but not given
//   back, until the same account signs in again. A different account discards every draft.

const SECRET_WORDS = new Set(["password", "passwd", "secret", "token", "key", "apikey", "cookie", "credential"]);

// words splits a key such as "apiKey", "api_key" or "X-Auth-Token" into lower-case words, with
// a plural "s" dropped.
const words = (key) =>
  key
    .replace(/([a-z0-9])([A-Z])/g, "$1 $2")
    .split(/[^A-Za-z0-9]+/)
    .filter(Boolean)
    .map((word) => word.toLowerCase().replace(/s$/, ""));

// holdsSecret reports whether any key in value, at any depth, names a secret.
export function holdsSecret(value) {
  if (value === null || typeof value !== "object") return false;
  return Object.entries(value).some(([key, inner]) => words(key).some((word) => SECRET_WORDS.has(word)) || holdsSecret(inner));
}

// admissible reports whether an offered draft may be kept under the policy.
function admissible(offered) {
  return (
    offered !== null &&
    typeof offered === "object" &&
    offered.eligible === true &&
    offered.sensitive === false &&
    Object.hasOwn(offered, "value") &&
    !holdsSecret(offered.value)
  );
}

export function createDrafts() {
  let account = null;
  let hidden = false;
  let byPath = new Map();

  return {
    // signIn records who is signed in. The same account gets its drafts back; another account
    // starts with none.
    signIn(user) {
      if (user !== account) byPath = new Map();
      account = user;
      hidden = false;
    },

    // expire hides every draft until the next signIn.
    expire() {
      hidden = true;
    },

    // keep stores what a view offered for path, or forgets the path's draft when the offer is
    // empty or refused. It reports whether the draft was kept.
    keep(path, offered) {
      if (!admissible(offered)) {
        byPath.delete(path);
        return false;
      }
      byPath.set(path, structuredClone(offered.value));
      return true;
    },

    // get gives back the draft for path, or null while drafts are hidden.
    get(path) {
      if (hidden || !byPath.has(path)) return null;
      return structuredClone(byPath.get(path));
    },

    // held reports whether any draft is kept, shown or not.
    held() {
      return byPath.size > 0;
    },
  };
}
