// The rules of a task in steps, with no DOM: their order, which step an address names, and how far a
// user may go. The last step follows the save and the one before it is the review. A step is
// reachable when every step before it passes its checks; the last step only after the save, and
// after the save nothing else. Add feed (add-feed-steps.js) and First-run setup (setup.js) use it.

/**
 * createStepFlow gives the rules for steps, in order.
 * @param {ReadonlyArray<{id: string, label: string, hint?: string}>} steps
 * @param {{param?: string}} [options] param names the query value the last step carries, if any
 */
export function createStepFlow(steps, { param = "" } = {}) {
  const ids = steps.map((step) => step.id);
  const first = ids[0];
  const done = ids[ids.length - 1];
  const review = ids[ids.length - 2];

  /** stepIndex is a step's place, from 0. */
  const stepIndex = (id) => ids.indexOf(id);

  return {
    stepIndex,

    /** stepOf is a step's description. */
    stepOf: (id) => steps[stepIndex(id)],

    /**
     * readStep reads the address: the step (the first when the address names none, or one that
     * does not exist), and, for the last step, the value of param.
     * @param {string} search
     * @returns {{step: string, after: string}}
     */
    readStep(search) {
      const query = new URLSearchParams(search);
      const step = query.get("step");
      return { step: ids.includes(step) ? step : first, after: (param && query.get(param)) || "" };
    },

    /**
     * stepSearch is the query for a step. The first step is the page's own address, with no query.
     * @param {string} step
     * @param {string} [after] the value of param, for the last step
     */
    stepSearch(step, after = "") {
      if (step === first) return "";
      const query = new URLSearchParams({ step });
      if (step === done && param && after) query.set(param, after);
      return `?${query}`;
    },

    /**
     * reachable is the step a user asking for target may see: target itself, or the first step
     * before it that fails its checks. With saved, only the last step; without, never the last.
     * @param {string} target
     * @param {{saved: boolean, fails: (step: string) => boolean}} state
     */
    reachable(target, { saved, fails }) {
      if (saved) return done;
      const end = Math.min(stepIndex(target), stepIndex(review));
      for (const step of ids.slice(0, end)) if (fails(step)) return step;
      return ids[end];
    },

    /** next is the step after this one before the save (the review is the last), or null. */
    next: (step) => (stepIndex(step) < stepIndex(review) ? ids[stepIndex(step) + 1] : null),

    /** previous is the step before this one, or null. Nothing comes before the first or after the save. */
    previous: (step) => (stepIndex(step) > 0 && step !== done ? ids[stepIndex(step) - 1] : null),
  };
}
