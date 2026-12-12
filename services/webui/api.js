// The one way the new interface talks to the API. request() never throws for an HTTP error or a
// lost connection: it returns an outcome for fromOutcome (states.js) to read. Only a request the
// caller aborted rejects, with the AbortError, since nobody is waiting for its answer.

// Every request carries this header (services/admin/auth.go). The admin server refuses a
// state-changing request without it, and answers a 401 with no Basic challenge when it is there,
// so the browser never shows its own password prompt over the expired-session state.
const APP_HEADER = "X-Podsync-Admin";

/**
 * @typedef {import("./states.js").Outcome} Outcome
 *
 * createApi wraps fetch. onUnauthorized runs on every 401, whoever made the request, so the shell
 * can end the session in one place.
 * @param {{fetch?: typeof fetch, onUnauthorized?: () => void}} [options]
 */
export function createApi({ fetch: fetcher = globalThis.fetch, onUnauthorized = () => {} } = {}) {
  /**
   * @param {string} path
   * @param {{method?: string, body?: any, headers?: Record<string, string>, signal?: AbortSignal}} [options]
   *   a plain object body is sent as JSON; FormData and strings are sent as they are.
   * @returns {Promise<Outcome & {ok: boolean}>}
   */
  async function request(path, { method = "GET", body, headers = {}, signal } = {}) {
    method = method.toUpperCase();
    const sent = { Accept: "application/json", ...headers, [APP_HEADER]: "1" };
    const json = body !== undefined && body !== null && Object.getPrototypeOf(body) === Object.prototype;
    if (json) sent["Content-Type"] = "application/json";

    let response;
    try {
      response = await fetcher(path, { method, headers: sent, body: json ? JSON.stringify(body) : body, credentials: "same-origin", signal });
    } catch (error) {
      if (error?.name === "AbortError") throw error;
      return { status: 0, method, ok: false, body: null, retryAfter: null };
    }
    if (response.status === 401) onUnauthorized();
    return {
      status: response.status,
      method,
      ok: response.ok,
      body: await readJSON(response),
      retryAfter: retryAfter(response.headers.get("Retry-After")),
    };
  }

  return { request };
}

async function readJSON(response) {
  if (!(response.headers.get("Content-Type") ?? "").includes("application/json")) return null;
  try {
    return await response.json();
  } catch {
    return null;
  }
}

// retryAfter reads a Retry-After header, in seconds or as an HTTP date, as whole seconds from now.
function retryAfter(value) {
  if (value === null || value.trim() === "") return null;
  if (/^\d+$/.test(value.trim())) return Number(value.trim());
  const at = Date.parse(value);
  return Number.isNaN(at) ? null : Math.max(0, Math.ceil((at - Date.now()) / 1000));
}
