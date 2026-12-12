import { describeSchedule } from "./schedule.js";
import { test } from "node:test";
import assert from "node:assert/strict";

test("an update period reads in its largest whole unit", () => {
  assert.equal(describeSchedule("@every 6h0m0s"), "Every 6 hours");
  assert.equal(describeSchedule("@every 1h0m0s"), "Every hour");
  assert.equal(describeSchedule("@every 24h0m0s"), "Every day");
  assert.equal(describeSchedule("@every 48h0m0s"), "Every 2 days");
  assert.equal(describeSchedule("@every 1h30m0s"), "Every 90 minutes");
  assert.equal(describeSchedule("@every 45s"), "Every 45 seconds");
});

test("descriptors and common cron expressions read as words, with the server's clock named", () => {
  assert.equal(describeSchedule("@hourly"), "Every hour");
  assert.equal(describeSchedule("@daily"), "Every day at 00:00 server time");
  assert.equal(describeSchedule("*/15 * * * *"), "Every 15 minutes");
  assert.equal(describeSchedule("0 * * * *"), "Every hour");
  assert.equal(describeSchedule("0 */2 * * *"), "Every 2 hours");
  assert.equal(describeSchedule("30 12 * * *"), "Every day at 12:30 server time");
  assert.equal(describeSchedule("0 14,22,6 * * 1-5"), "Every Monday to Friday at 06:00, 14:00 and 22:00 server time");
  assert.equal(describeSchedule("0 3 * * 1-3,5"), "Every Monday to Wednesday and Friday at 03:00 server time");
  assert.equal(describeSchedule("0 3 * * 0,6"), "Every Sunday and Saturday at 03:00 server time");
  assert.equal(describeSchedule("0 3 * * 7"), "Every Sunday at 03:00 server time", "7 is Sunday too");
  assert.equal(describeSchedule("0 3 * * 0-6"), "Every day at 03:00 server time");
});

test("no schedule, and a schedule it cannot put in words, are said plainly", () => {
  assert.equal(describeSchedule(""), "Not scheduled");
  assert.equal(describeSchedule(undefined), "Not scheduled");
  assert.equal(describeSchedule("0,15,30,45 7-19 * * 0"), "On a custom schedule: 0,15,30,45 7-19 * * 0");
  assert.equal(describeSchedule("0 3 1 * *"), "On a custom schedule: 0 3 1 * *");
  assert.equal(describeSchedule("0 25 * * *"), "On a custom schedule: 0 25 * * *");
  assert.equal(describeSchedule("@every soon"), "On a custom schedule: @every soon");
  assert.equal(describeSchedule("CRON_TZ=UTC 0 3 * * *"), "On a custom schedule: CRON_TZ=UTC 0 3 * * *");
});
