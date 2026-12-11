// The Users view: local accounts and the read-only group mapping.
(function () {
  // actionsFor lists what can be done to an account. The recovery administrator cannot be
  // disabled: it is the way in when the identity provider is down.
  function actionsFor(user) {
    if (user.recovery) return ["password"];
    return [user.disabled ? "enable" : "disable", "password"];
  }

  // errorText turns a failed apiSend result into a sentence, listing field errors when there are any.
  function errorText(result) {
    const error = result && result.data && result.data.error;
    if (!error) return `Request failed (${result ? result.status : "no response"}).`;
    const fields = error.fields ? Object.entries(error.fields).map(([field, text]) => `${field}: ${text}`) : [];
    return fields.length ? fields.join("; ") : error.message || `Request failed (${result.status}).`;
  }

  const roleLabel = { administrator: "Administrator", listener: "Listener" };
  const actionLabel = { disable: "Disable", enable: "Enable", password: "Reset password" };

  function say(text, kind) {
    const message = document.getElementById("users-message");
    message.className = `notice${kind ? " " + kind : ""}`;
    message.textContent = text;
    message.hidden = !text;
  }

  function passwordForm(user, done) {
    const input = el("input", { type: "password", autocomplete: "new-password", "aria-label": `New password for ${user.username}` });
    const form = el("form", { class: "user-password" }, [input, el("button", { class: "button small-button", type: "submit", text: "Save" })]);
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      const result = await apiSend("POST", `api/v1/users/${encodeURIComponent(user.username)}/password`, { password: input.value });
      if (result.ok) {
        say(`Password for ${user.username} reset. Their sessions have ended, so they sign in again with the new password.`);
        done();
      } else {
        say(errorText(result), "error");
      }
    });
    return form;
  }

  function row(user) {
    const status = user.recovery ? "Recovery account" : user.disabled ? "Disabled" : "Active";
    const actions = el("td", { class: "user-actions" });
    for (const action of actionsFor(user)) {
      const button = el("button", { class: "button small-button", type: "button", text: actionLabel[action] });
      button.addEventListener("click", async () => {
        if (action === "password") {
          actions.replaceChildren(passwordForm(user, load));
          return;
        }
        const result = await apiSend("POST", `api/v1/users/${encodeURIComponent(user.username)}/${action}`);
        if (!result.ok) {
          say(errorText(result), "error");
          return;
        }
        say(action === "disable" ? `${user.username} is disabled and signed out everywhere.` : `${user.username} can sign in again.`);
        load();
      });
      actions.append(button);
    }
    return el("tr", {}, [
      el("td", { text: user.username }),
      el("td", { text: roleLabel[user.role] || user.role }),
      el("td", { text: status }),
      actions,
    ]);
  }

  function renderMapping(access) {
    const list = document.getElementById("access-mapping");
    const groups = (names) => (names.length ? names.join(", ") : "none");
    list.replaceChildren(
      el("dt", { text: "Administrators" }), el("dd", { text: groups(access.administrator_groups) }),
      el("dt", { text: "Listeners" }), el("dd", { text: groups(access.listener_groups) }),
      el("dt", { text: "Identity provider sign-in" }), el("dd", { text: access.oidc ? "On" : "Off" }),
    );
  }

  async function load() {
    try {
      const [users, access] = await Promise.all([api("api/v1/users"), api("api/v1/access")]);
      document.getElementById("users-rows").replaceChildren(...users.map(row));
      renderMapping(access);
    } catch (err) {
      say(`Could not load accounts: ${err.message}`, "error");
    }
  }

  if (typeof document !== "undefined") {
    document.addEventListener("DOMContentLoaded", () => {
      const form = document.getElementById("user-create");
      form.addEventListener("submit", async (event) => {
        event.preventDefault();
        const result = await apiSend("POST", "api/v1/users", { username: form.username.value, password: form.password.value, role: form.role.value });
        if (!result.ok) {
          say(errorText(result), "error");
          return;
        }
        say(`${result.data.username} was added.`);
        form.reset();
        load();
      });
    });
  }

  if (typeof window !== "undefined") window.PodsyncUsers = { show: load, actionsFor, errorText };
  if (typeof module !== "undefined") module.exports = { actionsFor, errorText };
})();
