// The admin sign-in page. It is served without sign-in, so it uses only the sign-in endpoints.
(function () {
  // messageFor turns a failed sign-in response into a sentence for the person signing in.
  function messageFor(status, body) {
    if (status === 401) return "Wrong username or password.";
    if (status === 403) return (body && body.error && body.error.message) || "This account cannot use the admin interface.";
    if (status === 429) return "Too many sign-in attempts. Wait 15 minutes, then try again.";
    if (status === 422) return "Enter a username and a password.";
    return (body && body.error && body.error.message) || "Sign-in failed. Try again.";
  }

  // safeNext is where to go after signing in: the page the server sent the browser here from, when
  // it is a path on this server, else the admin home. Anything else could leave the site: "//host"
  // and "/\host" name another host, and browsers drop tabs and newlines before reading a URL.
  function safeNext(next) {
    const local = typeof next === "string" && next.startsWith("/") && !next.startsWith("//") && !/[\\\u0000-\u001f\u007f]/.test(next);
    return local ? next : "./";
  }

  async function signIn(form, message) {
    message.hidden = true;
    const button = form.querySelector('button[type="submit"]');
    button.disabled = true;
    try {
      const response = await fetch("api/v1/session", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", Accept: "application/json", "X-Podsync-Admin": "1" },
        body: JSON.stringify({ username: form.username.value, password: form.password.value }),
      });
      if (response.ok) {
        window.location.assign(safeNext(new URLSearchParams(window.location.search).get("next")));
        return;
      }
      let body = null;
      try {
        body = await response.json();
      } catch (err) {
        body = null;
      }
      message.textContent = messageFor(response.status, body);
    } catch (err) {
      message.textContent = "Podsync could not be reached.";
    } finally {
      button.disabled = false;
    }
    message.hidden = false;
  }

  if (typeof document !== "undefined") {
    document.addEventListener("DOMContentLoaded", () => {
      const form = document.getElementById("login-form");
      const message = document.getElementById("login-message");
      form.addEventListener("submit", (event) => {
        event.preventDefault();
        signIn(form, message);
      });
      fetch("api/v1/session/methods", { credentials: "same-origin", headers: { Accept: "application/json" } })
        .then((response) => (response.ok ? response.json() : {}))
        .then((methods) => {
          if (methods.oidc) document.getElementById("login-oidc").hidden = false;
        })
        .catch(() => {});
    });
  }

  if (typeof window !== "undefined") window.PodsyncLogin = { messageFor, safeNext };
  if (typeof module !== "undefined") module.exports = { messageFor, safeNext };
})();
