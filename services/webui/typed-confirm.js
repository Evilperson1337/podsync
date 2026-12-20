import { h } from "./components/base.js";

/**
 * typedConfirmation is the last step of a destructive action's shared safeguard (pkg/safeguard,
 * docs/admin.md): the text the server's plan says to type, a labelled field, and the action's
 * button, enabled only while the field holds that text exactly. The server checks the text and the
 * plan's token again, so this only spares a request that would be refused.
 *
 * @param {{confirm: string, actionLabel: string, onConfirm: (typed: string) => (Promise<void> | void)}} options
 * onConfirm receives the text as typed, for the request to send.
 * @returns {HTMLFormElement}
 */
export function typedConfirmation({ confirm, actionLabel, onConfirm }) {
  const button = h("button", { type: "submit", class: "ps-primary is-destructive", disabled: true }, actionLabel);
  const sync = () => { button.disabled = input.value !== confirm; };
  const input = h("input", { type: "text", autocomplete: "off", autocapitalize: "off", spellcheck: "false", oninput: sync });
  return h("form", { class: "ps-typed-confirm", onsubmit: async (event) => {
    event.preventDefault();
    if (input.value !== confirm) return;
    button.disabled = true;
    try {
      await onConfirm(input.value);
    } finally {
      sync();
    }
  } }, h("label", {}, h("span", {}, "Type ", h("code", {}, confirm), " to confirm"), input), button);
}
