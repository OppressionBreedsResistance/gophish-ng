import { useEffect, useLayoutEffect, useState } from "preact/hooks";

const dateTime = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
const seconds = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });

/** Go encodes a missing time as year 1. */
export const hasDate = (s?: string): s is string => !!s && !s.startsWith("0001-");
export const fmtDate = (s?: string): string => (hasDate(s) ? dateTime.format(new Date(s)) : "–");
export const fmtSeconds = (s: string | number): string => seconds.format(new Date(s));
export const plural = (n: number, one: string, many = `${one}s`): string => `${n.toLocaleString("en-GB")} ${n === 1 ? one : many}`;
export const percent = (n: number, total: number): number => (total ? Math.round((n / total) * 100) : 0);

export function fmtSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} kB`;
  return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
}

/** Date in the format of <input type="datetime-local">, in local time. */
export function toLocalInput(d: Date): string {
  return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
}

/** Whether every word of a search occurs in the text. */
export function matches(text: string, search: string): boolean {
  const t = text.toLowerCase();
  return search.toLowerCase().split(/\s+/).every((w) => t.includes(w));
}

/** Whether a form field probably holds a secret that shouldn't be on screen by default. */
export const isSecretField = (name: string): boolean => /pass|pwd|has[lł]|secret|token|otp|cvv|cvc|(^|[^a-z])pin([^a-z]|$)/i.test(name);

/** How fast n emails go out between two times. Empty when there is nothing to spread. */
export function pace(from: number, to: number, n: number): string {
  const minutes = (to - from) / 60_000;
  if (!n || !(minutes > 0)) return "";
  const each = minutes / n;
  return each >= 1 ? `About one email every ${each < 10 ? each.toFixed(1) : Math.round(each)} min` : `About ${Math.round(1 / each)} emails a minute`;
}

export const errorText = (e: unknown): string => (e instanceof Error ? e.message : String(e));

export function download(content: Blob | string, name: string): void {
  // Without the byte order mark Excel misreads Polish letters.
  const url = URL.createObjectURL(typeof content === "string" ? new Blob(["\ufeff", content], { type: "text/csv;charset=utf-8" }) : content);
  const a = Object.assign(document.createElement("a"), { href: url, download: name });
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

export type Loaded<V> = { data?: V; error?: string; reload: () => Promise<void> };

/** Loads data once and again on reload(), keeping the old data meanwhile. */
export function useLoad<V>(load: () => Promise<V>): Loaded<V> {
  const [state, setState] = useState<{ data?: V; error?: string }>({});
  const reload = async () => {
    try {
      const data = await load();
      setState({ data });
    } catch (e) {
      setState((s) => ({ ...s, error: errorText(e) }));
    }
  };
  useEffect(() => void reload(), []);
  return { ...state, reload };
}

/**
 * Asks before leaving the page while there are unsaved changes. A layout effect, because the editors leave right after
 * saving, and other effects only run once the browser has painted: it would still ask then.
 */
export function useUnsaved(dirty: boolean): void {
  useLayoutEffect(() => {
    if (!dirty) return;
    const ask = (e: BeforeUnloadEvent) => e.preventDefault();
    addEventListener("beforeunload", ask);
    return () => removeEventListener("beforeunload", ask);
  }, [dirty]);
}

export function useDebounced<V>(value: V, ms: number): V {
  const [v, setV] = useState(value);
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms);
    return () => clearTimeout(t);
  }, [value, ms]);
  return v;
}

/** Status wording and tone, shared by every list. */
export const STATUS: Record<string, { label: string; tone: string }> = {
  "In progress": { label: "In progress", tone: "active" },
  Queued: { label: "Scheduled", tone: "wait" },
  Completed: { label: "Completed", tone: "done" },
  "Emails Sent": { label: "Emails sent", tone: "active" },
  Created: { label: "Created", tone: "wait" },
  Scheduled: { label: "Waiting to be sent", tone: "wait" },
  Sending: { label: "Sending", tone: "wait" },
  Retrying: { label: "Retrying", tone: "warn" },
  Error: { label: "Sending failed", tone: "bad" },
  "Not queued": { label: "Not sent, not queued", tone: "wait" },
  "Email Sent": { label: "Sent", tone: "s1" },
  "Email Opened": { label: "Opened", tone: "s2" },
  "Clicked Link": { label: "Clicked", tone: "s3" },
  "Submitted Data": { label: "Submitted data", tone: "s4" },
};

/** Shows a message once the next page has loaded. */
export function toastLater(text: string): void {
  sessionStorage.setItem("gophish.toast", text);
}
