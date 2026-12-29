// Submitted passwords. The server stores them encrypted, and gives them out
// only for the read code of the user.
import { isSecretField } from "./lib.ts";
import type { Event } from "./types.ts";

type Fields = Record<string, string[]>;

export interface Details {
  payload?: Fields;
  browser?: Record<string, string>;
  error?: string;
  /** The encrypted fields, and how many there are that the page doesn't have. Without a key they weren't saved. */
  sealed?: { id: string; fields: string[]; others?: number; key?: string; data?: string };
}

/** The passwords read so far, by the id of the submission. */
export type Passwords = Record<string, Fields>;

export function detailsOf(e: Event): Details {
  try {
    return e.details ? (JSON.parse(e.details) as Details) : {};
  } catch {
    return {};
  }
}

const HIDDEN = "(hidden)";
export const NOT_SAVED = "(not saved)";

/** Puts the encrypted fields among the others, as far as they were read. */
export function withPasswords({ sealed, ...d }: Details, read: Passwords): Details {
  if (!sealed) return d;
  const instead = [sealed.key ? HIDDEN : NOT_SAVED];
  const names = [...sealed.fields, ...(sealed.others ? [sealed.others > 1 ? `(${sealed.others} other fields)` : "(other field)"] : [])];
  return { ...d, payload: { ...d.payload, ...(read[sealed.id] ?? Object.fromEntries(names.map((f) => [f, instead]))) } };
}

/** Whether a field shouldn't be shown before the user asks for it. */
export const isPasswordOf = (d: Details, field: string): boolean => !Object.hasOwn(d.payload ?? {}, field) || isSecretField(field);

/** The submissions that take a read code which wasn't entered yet. */
export const sealedIds = (events: Event[], read: Passwords = {}): string[] =>
  events.map((e) => detailsOf(e).sealed).filter((s) => s?.key && !read[s.id]).map((s) => s!.id);

/** Whether there is anything the export could leave out. */
export const hasPasswords = (events: Event[]): boolean =>
  events.some((e) => { const d = detailsOf(e); return !!d.sealed || Object.entries(d.payload ?? {}).some(([k, v]) => isSecretField(k) && [v].flat().join("")); });

/** The events for the export, with the passwords or without. */
export function exportEvents(events: Event[], read: Passwords, include: boolean): Event[] {
  return events.map((e) => {
    if (!hasPasswords([e])) return e;
    const d = detailsOf(e);
    const all = withPasswords(d, include ? read : {});
    // Older versions stored them as they are
    if (!include) for (const k of Object.keys(d.payload ?? {})) if (isSecretField(k)) all.payload = { ...all.payload, [k]: [HIDDEN] };
    return { ...e, details: JSON.stringify(all) };
  });
}
