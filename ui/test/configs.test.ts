import assert from "node:assert/strict";
import { test } from "node:test";
import { byName, options } from "../src/configs.ts";

test("names used twice say which one is meant", () => {
  const list = [{ name: "B", id: 1 }, { name: "A", id: 2 }, { name: "B", id: 3 }];
  assert.deepEqual(options(list), [{ value: "A", label: "A" }, { value: "B", label: "B (newest of 2)" }]);
  assert.equal(byName(list, "B")!.id, 3);
});
