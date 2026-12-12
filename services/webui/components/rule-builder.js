import { Component, define, h, visuallyHidden } from "./base.js";

// ps-rule-builder edits a list of {field, op, value} rules drawn from the given fields and ops
// vocabularies. Every change emits ps-rules-change with the whole list. Edits within a row do not
// re-render, so typing keeps its caret; adding or removing a row does, and moves focus sensibly.
export class RuleBuilder extends Component {
  static props = { fields: [], ops: [], label: "Rules" };

  #rules = [];

  get rules() {
    return this.#rules.map((rule) => ({ ...rule }));
  }
  set rules(rules) {
    this.#rules = (rules ?? []).map((rule) => ({ field: rule.field, op: rule.op, value: rule.value ?? "" }));
    this.update();
  }

  render() {
    this.paint(
      h(
        "fieldset",
        { class: "ps-rule-builder" },
        h("legend", {}, this.label),
        this.#rules.length
          ? h("ol", {}, this.#rules.map((rule, index) => this.row(rule, index)))
          : h("p", { class: "ps-muted" }, "No rules yet."),
        h("button", { type: "button", "data-key": "add", onclick: () => this.add() }, "Add rule"),
      ),
    );
  }

  row(rule, index) {
    const n = index + 1;
    const edit = (key) => (event) => {
      this.#rules[index][key] = event.target.value;
      this.changed();
    };
    const choice = (key, name, vocabulary) => {
      const select = h(
        "select",
        { "data-key": `${key}-${index}`, onchange: edit(key) },
        vocabulary.map((item) => h("option", { value: item.id, selected: item.id === rule[key] }, item.label)),
      );
      select.value = rule[key];
      return h("label", {}, visuallyHidden(`Rule ${n} ${name}`), select);
    };
    return h(
      "li",
      { class: "ps-rule" },
      choice("field", "field", this.fields),
      choice("op", "condition", this.ops),
      h("label", {}, visuallyHidden(`Rule ${n} value`), h("input", { type: "text", "data-key": `value-${index}`, value: rule.value, oninput: edit("value") })),
      h("button", { type: "button", "data-key": `remove-${index}`, "aria-label": `Remove rule ${n}`, onclick: () => this.remove(index) }, "Remove"),
    );
  }

  add() {
    this.#rules.push({ field: this.fields[0]?.id ?? "", op: this.ops[0]?.id ?? "", value: "" });
    this.render();
    this.querySelector(`[data-key="field-${this.#rules.length - 1}"]`)?.focus();
    this.changed();
  }

  remove(index) {
    this.#rules.splice(index, 1);
    this.render();
    const next = Math.min(index, this.#rules.length - 1);
    (this.querySelector(`[data-key="remove-${next}"]`) ?? this.querySelector('[data-key="add"]')).focus();
    this.changed();
  }

  changed() {
    this.emit("ps-rules-change", { rules: this.rules });
  }
}

define("ps-rule-builder", RuleBuilder);
