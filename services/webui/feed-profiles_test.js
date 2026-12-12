import { test } from "node:test";
import assert from "node:assert/strict";
import { PROFILE_FIELDS, describe, labelOf, processingOf, provenanceText } from "./feed-profiles.js";
import { SETTINGS } from "./feed-settings.js";

test("a profile carries exactly the Processing section's settings", () => {
  const processing = SETTINGS.filter((setting) => setting.step === "processing" && !setting.name.includes("[]")).map((setting) => setting.name);
  assert.deepEqual(
    PROFILE_FIELDS.filter((field) => !processing.includes(field)),
    [],
  );
  assert.deepEqual(
    processing.filter((field) => !PROFILE_FIELDS.includes(field) && !field.startsWith("signature_rules.")),
    [],
    "a new Processing setting must be added to the server's profileFields and PROFILE_FIELDS",
  );
  assert.equal(labelOf("silence.min_seconds"), "Shortest silence (seconds)");
});

test("processingOf reads only the profile settings a feed sets, as a copy", () => {
  const feed = {
    url: "https://example.com",
    custom: { title: "Show", sponsorblock: { enabled: true, categories: ["sponsor"] } },
    silence: { enabled: false },
    signature_rules: [{ file: "intro.wav", action: "cut_before" }],
  };
  const values = processingOf(feed);
  assert.deepEqual(values, {
    "custom.sponsorblock.enabled": true,
    "custom.sponsorblock.categories": ["sponsor"],
    "silence.enabled": false,
    signature_rules: [{ file: "intro.wav", action: "cut_before" }],
  });
  values.signature_rules[0].file = "changed.wav";
  assert.equal(feed.signature_rules[0].file, "intro.wav");
  assert.deepEqual(processingOf(undefined), {});
});

test("values and provenance are written in words", () => {
  assert.equal(describe(null), "Not set (default)");
  assert.equal(describe(true), "On");
  assert.equal(describe(["sponsor", "intro"]), "sponsor, intro");
  assert.equal(describe([{ file: "intro.wav", action: "cut_before" }]), "intro.wav (cut_before)");
  assert.equal(describe(3), "3");
  assert.equal(provenanceText(null), "These settings were not copied from a profile.");
  const copied = { profile_name: "Talk", copied_revision: 1, profile_revision: 1, copied_at: "" };
  assert.equal(provenanceText(copied), "Copied from “Talk”.");
  assert.match(provenanceText({ ...copied, profile_revision: 2 }), /The profile has changed since/);
});
