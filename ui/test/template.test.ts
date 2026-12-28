import assert from "node:assert/strict";
import { test } from "node:test";
import { setTracker } from "../src/tracker.ts";

test("adds and removes the tracking image", () => {
  assert.equal(setTracker("<body>a</body>", true), "<body>a{{.Tracker}}</body>");
  assert.equal(setTracker("<p>a</p>", true), "<p>a</p>{{.Tracker}}");
  assert.equal(setTracker("a{{.Tracker}}b", true), "a{{.Tracker}}b");
  assert.equal(setTracker('<img src="{{.TrackingURL}}">', true), '<img src="{{.TrackingURL}}">');
  assert.equal(setTracker("<body>a{{.Tracker}}</body>", false), "<body>a</body>");
});
