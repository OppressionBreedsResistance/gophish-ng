import assert from "node:assert/strict";
import { beforeEach, test } from "node:test";
import { EMPTY, listDrafts, removeDraft, saveDraft } from "../src/drafts.ts";

const store = new Map<string, string>();
Object.assign(globalThis, { sessionStorage: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v) } });
beforeEach(() => store.clear());

test("each campaign keeps its own draft, newest first", () => {
  saveDraft({ id: "a", at: 1, draft: { ...EMPTY, name: "A" } });
  saveDraft({ id: "b", at: 2, copied: "X", draft: { ...EMPTY, name: "Copy of X" } });
  saveDraft({ id: "a", at: 3, draft: { ...EMPTY, name: "A2" } });
  assert.deepEqual(listDrafts().map((s) => s.draft.name), ["A2", "Copy of X"]);
  removeDraft("a");
  assert.deepEqual(listDrafts().map((s) => s.id), ["b"]);
});

test("only the newest twenty are kept, and broken storage is ignored", () => {
  for (let i = 0; i < 22; i++) saveDraft({ id: String(i), at: i, draft: EMPTY });
  assert.deepEqual(listDrafts().map((s) => s.id), Array.from({ length: 20 }, (_, i) => String(21 - i)));
  store.set("gophish.campaignDrafts", "{broken");
  assert.deepEqual(listDrafts(), []);
});
