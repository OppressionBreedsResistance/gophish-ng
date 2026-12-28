// Campaigns that were started in the wizard but not launched. They live as
// long as the browser tab.
export interface Draft {
  type: "email" | "sms";
  name: string;
  url: string;
  template: string;
  page: string;
  profile: string;
  host: boolean;
  groups: string[];
  later: boolean;
  launch: string;
  spread: boolean;
  end: string;
}
export interface SavedDraft {
  id: string;
  at: number;
  /** Name of the campaign it was copied from. */
  copied?: string;
  draft: Draft;
}
export const EMPTY: Draft = { type: "email", name: "", url: "", template: "", page: "", profile: "", host: false, groups: [], later: false, launch: "", spread: false, end: "" };

const KEY = "gophish.campaignDrafts";
const MAX = 20;

/** Newest first. */
export function listDrafts(): SavedDraft[] {
  try {
    const list = JSON.parse(sessionStorage.getItem(KEY) ?? "[]") as SavedDraft[];
    return list.map((s) => ({ ...s, draft: { ...EMPTY, ...s.draft } })).sort((a, b) => b.at - a.at);
  } catch {
    return [];
  }
}
export function saveDraft(s: SavedDraft): void {
  sessionStorage.setItem(KEY, JSON.stringify([s, ...listDrafts().filter((x) => x.id !== s.id)].slice(0, MAX)));
}
export function removeDraft(id: string): void {
  sessionStorage.setItem(KEY, JSON.stringify(listDrafts().filter((x) => x.id !== id)));
}
