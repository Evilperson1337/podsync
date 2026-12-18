// describeSchedule puts a feed's update schedule in plain words. The server reports the schedule as
// the cron spec it runs: "@every <Go duration>" for update_period, a descriptor such as "@daily",
// or a five-field cron expression for cron_schedule. Cron times are the server's clock, so they say
// so. A spec this does not recognise is shown as it is, never guessed at.

const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

const DESCRIPTORS = {
  "@hourly": "Every hour",
  "@daily": "Every day at 00:00 server time",
  "@midnight": "Every day at 00:00 server time",
  "@weekly": "Every Sunday at 00:00 server time",
  "@monthly": "On the 1st of every month at 00:00 server time",
  "@yearly": "Every 1 January at 00:00 server time",
  "@annually": "Every 1 January at 00:00 server time",
};

const UNITS = [
  ["day", 86_400],
  ["hour", 3_600],
  ["minute", 60],
  ["second", 1],
];

const count = (n, unit) => (n === 1 ? unit : `${n} ${unit}s`);

/**
 * describeSchedule is a schedule spec in plain words.
 * @param {string | undefined} spec
 * @returns {string}
 */
export function describeSchedule(spec) {
  const text = (spec ?? "").trim();
  if (!text) return "Not scheduled";
  if (Object.hasOwn(DESCRIPTORS, text)) return DESCRIPTORS[text];
  const every = /^@every\s+(\S+)$/.exec(text);
  if (every) {
    const seconds = goDuration(every[1]);
    return seconds ? `Every ${interval(seconds)}` : custom(text);
  }
  return cron(text) ?? custom(text);
}

const custom = (text) => `On a custom schedule: ${text}`;

// goDuration reads a Go duration such as "6h0m0s" or "90m" as whole seconds, or null.
function goDuration(text) {
  const match = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$/.exec(text);
  if (!match || text === "") return null;
  const [, h = 0, m = 0, s = 0] = match;
  return Number(h) * 3600 + Number(m) * 60 + Number(s) || null;
}

// interval names a period in its largest whole unit: "day", "6 hours", "90 minutes".
function interval(seconds) {
  const [unit, size] = UNITS.find(([, size]) => seconds % size === 0);
  return count(seconds / size, unit);
}

// cron describes the five-field forms people write most: every N minutes or hours, and set times
// on every day or on some days of the week. Anything else is null.
function cron(text) {
  const fields = text.split(/\s+/);
  if (fields.length !== 5) return null;
  const [minute, hour, dom, month, dow] = fields;
  if (dom !== "*" || month !== "*") return null;

  const step = (field) => (field === "*" ? 1 : Number(/^\*\/(\d+)$/.exec(field)?.[1]) || null);
  if (hour === "*" && dow === "*" && step(minute)) return `Every ${count(step(minute), "minute")}`;
  if (minute === "0" && dow === "*" && step(hour)) return `Every ${count(step(hour), "hour")}`;

  const minutes = numbers(minute, 59);
  const hours = numbers(hour, 23);
  if (minutes?.length !== 1 || !hours) return null;
  const times = hours.map((h) => `${pad(h)}:${pad(minutes[0])}`);
  const at = `at ${list(times)} server time`;
  if (dow === "*") return `Every day ${at}`;
  const days = weekdays(dow);
  return days ? `Every ${days} ${at}` : null;
}

const pad = (n) => String(n).padStart(2, "0");

// numbers reads a cron field of numbers, ranges and lists ("6", "1-5", "6,14,22") up to max, in
// order, or null for anything else.
function numbers(field, max) {
  const values = new Set();
  for (const part of field.split(",")) {
    const match = /^(\d+)(?:-(\d+))?$/.exec(part);
    if (!match) return null;
    const from = Number(match[1]);
    const to = Number(match[2] ?? match[1]);
    if (from > to || to > max) return null;
    for (let n = from; n <= to; n++) values.add(n);
  }
  return [...values].sort((a, b) => a - b);
}

// weekdays names the days of a day-of-week field, with runs of three or more as "Monday to Friday".
function weekdays(field) {
  const read = numbers(field, 7);
  if (!read) return null;
  // Sunday is 0 or 7.
  const days = [...new Set(read.map((day) => day % 7))].sort((a, b) => a - b);
  if (days.length === 7) return "day";
  const runs = [];
  for (const day of days) {
    const last = runs.at(-1);
    if (last && last[1] === day - 1) last[1] = day;
    else runs.push([day, day]);
  }
  return list(runs.flatMap(([from, to]) => (to - from >= 2 ? [`${DAYS[from]} to ${DAYS[to]}`] : DAYS.slice(from, to + 1))));
}

// list joins words as "a", "a and b", or "a, b and c".
function list(words) {
  return words.length < 2 ? words.join("") : `${words.slice(0, -1).join(", ")} and ${words.at(-1)}`;
}
