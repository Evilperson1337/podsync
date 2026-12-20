// The steps of Add feed: their order and the rules of step-flow.js. Processing comes only after the
// save, and its address names the feed that was saved.
import { createStepFlow } from "./step-flow.js";

export const STEPS = Object.freeze([
  { id: "source", label: "Source", hint: "Find a channel or playlist" },
  { id: "metadata", label: "Metadata", hint: "Podcast identity" },
  { id: "settings", label: "Settings", hint: "Output, schedule and filters" },
  { id: "review", label: "Review", hint: "Confirm and save" },
  { id: "processing", label: "Processing", hint: "The first update" },
]);

const flow = createStepFlow(STEPS, { param: "feed" });

export const { stepIndex, stepOf, stepSearch, reachable, next, previous } = flow;

/**
 * readStep reads the address: the step (Source when the address names none, or one that does not
 * exist), and, for Processing, the ID of the feed that was saved.
 * @param {string} search
 * @returns {{step: string, feedId: string}}
 */
export function readStep(search) {
  const { step, after } = flow.readStep(search);
  return { step, feedId: after };
}
