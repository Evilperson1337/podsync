// The controls of feed-form.js fields, as Add feed and Feed configuration draw them: a label, a
// native control named after the field, the schema's help, and a place for an error that the
// control is described by while it shows.
import { h } from "./components/base.js";

/**
 * @typedef {object} FieldEntry
 * @property {Element} wrap the field's container, data-field set to its name
 * @property {Element} control the named control
 * @property {Element} error
 * @property {Element | null} help
 * @property {string[]} notes ids of other text that always describes the control
 */

/**
 * drawField builds a field's control.
 * @param {import("./feed-form.js").Field} field
 * @param {{id: string, name?: string, notes?: string[], disabled?: boolean, placeholder?: string}} options
 *   name is the control's name when it is not the field's (an item of a list)
 * @returns {FieldEntry}
 */
export function drawField(field, { id, name = field.name, notes = [], disabled = false, placeholder = field.placeholder }) {
  const help = field.help ? h("p", { class: "ps-field-help", id: `${id}-help` }, field.help) : null;
  const error = h("p", { class: "ps-field-error", id: `${id}-error`, hidden: true });
  let control;
  if (field.control === "checkbox") {
    control = h("input", { type: "checkbox", id, name, disabled });
  } else if (field.control === "select") {
    control = h("select", { id, name, disabled }, field.options.map(([value, label]) => h("option", { value }, label)));
    control.value = field.options[0][0];
  } else if (field.control === "textarea" || field.control === "list") {
    const list = field.control === "list";
    control = h("textarea", { id, name, rows: "3", placeholder: list ? (placeholder ?? "One per line") : placeholder, disabled, spellcheck: list ? "false" : null });
  } else {
    // A secret is never shown: its control starts empty, and typing replaces the stored value.
    control = h("input", {
      type: field.secret ? "password" : field.control === "url" ? "url" : "text",
      id,
      name,
      inputmode: { integer: "numeric", number: "decimal", url: "url" }[field.control] ?? null,
      autocomplete: field.secret ? "new-password" : "off",
      spellcheck: "false",
      placeholder,
      disabled,
    });
  }
  const entry = { wrap: null, control, error, help, notes };
  entry.wrap =
    field.control === "checkbox"
      ? h("div", { class: "ps-field ps-field-check", "data-field": name }, h("label", { for: id }, control, h("span", {}, field.label)), help, error)
      : h("div", { class: "ps-field", "data-field": name }, h("label", { for: id }, field.label), control, help, error);
  describe(entry, false);
  return entry;
}

/**
 * showError puts a message under a field, or takes it away for "". A field with an error is
 * marked invalid, described by the message, and opened if it is inside a closed disclosure.
 * @param {FieldEntry} entry
 * @param {string} message
 */
export function showError(entry, message) {
  entry.error.textContent = message;
  entry.error.hidden = !message;
  if (message) entry.control.setAttribute("aria-invalid", "true");
  else entry.control.removeAttribute("aria-invalid");
  describe(entry, Boolean(message));
  if (message) entry.wrap.closest("details")?.setAttribute("open", "");
}

function describe(entry, withError) {
  const ids = [entry.help?.id, ...entry.notes, withError ? entry.error.id : null].filter(Boolean);
  if (ids.length) entry.control.setAttribute("aria-describedby", ids.join(" "));
  else entry.control.removeAttribute("aria-describedby");
}
