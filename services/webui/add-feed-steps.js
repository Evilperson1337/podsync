// The steps of Add feed, with no DOM: their order, which step an address names, and how far a
// user may go. A step is reachable when every step before it passes its checks; Processing only
// after the save, and after the save nothing else.

export const STEPS = Object.freeze([
  { id: "source", label: "Source", hint: "Find a channel or playlist" },
  { id: "metadata", label: "Metadata", hint: "Podcast identity" },
  { id: "settings", label: "Settings", hint: "Output, schedule and filters" },
  { id: "review", label: "Review", hint: "Confirm and save" },
  { id: "processing", label: "Processing", hint: "The first update" },
]);

const IDS = STEPS.map((step) => step.id);

/** stepIndex is a step's place, from 0. */
export const stepIndex = (id) => IDS.indexOf(id);

/** stepOf is a step's description. */
export const stepOf = (id) => STEPS[stepIndex(id)];

/**
 * readStep reads the address: the step (Source when the address names none, or one that does not
 * exist), and, for Processing, the ID of the feed that was saved.
 * @param {string} search
 * @returns {{step: string, feedId: string}}
 */
export function readStep(search) {
  const query = new URLSearchParams(search);
  const step = query.get("step");
  return { step: IDS.includes(step) ? step : "source", feedId: query.get("feed") ?? "" };
}

/**
 * stepSearch is the query for a step. Source is the page's own address, with no query.
 * @param {string} step
 * @param {string} [feedId] for Processing
 */
export function stepSearch(step, feedId = "") {
  if (step === "source") return "";
  const query = new URLSearchParams({ step });
  if (step === "processing" && feedId) query.set("feed", feedId);
  return `?${query}`;
}

/**
 * reachable is the step a user asking for target may see: target itself, or the first step
 * before it that fails its checks. With saved, only Processing; without, never Processing.
 * @param {string} target
 * @param {{saved: boolean, fails: (step: string) => boolean}} state
 */
export function reachable(target, { saved, fails }) {
  if (saved) return "processing";
  const end = Math.min(stepIndex(target), stepIndex("review"));
  for (const step of IDS.slice(0, end)) if (fails(step)) return step;
  return IDS[end];
}

/** next is the step after this one before the save (Review is the last), or null. */
export const next = (step) => (stepIndex(step) < stepIndex("review") ? IDS[stepIndex(step) + 1] : null);

/** previous is the step before this one, or null. Nothing comes before Source or after the save. */
export const previous = (step) => (stepIndex(step) > 0 && step !== "processing" ? IDS[stepIndex(step) - 1] : null);
