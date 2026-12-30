import type { Passwords } from "./passwords.ts";
import type * as T from "./types.ts";

export interface Boot {
  user: string;
  apiKey: string;
  admin: boolean;
  version: string;
  title: string;
  twoFactor: boolean;
  /** How many recovery codes are left. */
  recoveryCodes: number;
  /** When the code for submitted passwords was created, or empty. */
  readCode: string;
  flashes: { Type: string; Message: string }[] | null;
}

export const boot = JSON.parse(document.getElementById("boot")!.textContent!) as Boot;

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.status = status;
  }
}

/** Gets the current API key after it was replaced in another tab. */
async function renewKey(): Promise<boolean> {
  try {
    const page = new DOMParser().parseFromString(await (await fetch("/settings")).text(), "text/html");
    const now = JSON.parse(page.getElementById("boot")?.textContent ?? "{}") as Partial<Boot>;
    if (!now.apiKey || now.user !== boot.user || now.apiKey === boot.apiKey) return false;
    boot.apiKey = now.apiKey;
    return true;
  } catch {
    return false;
  }
}

async function send(method: string, path: string, body?: unknown, opened?: string, retry = true): Promise<Response> {
  let res: Response;
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers: { Authorization: `Bearer ${boot.apiKey}`, ...(body === undefined ? {} : { "Content-Type": "application/json" }), ...(opened && { "If-Match": `"${opened}"` }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError("Can't reach the gophish server. Check your connection and try again.", 0);
  }
  if (res.status === 401) {
    if (retry && (await renewKey())) return send(method, path, body, opened, false);
    throw new ApiError("You are signed out. Sign in as the same user in another tab, then try again here. What you typed stays.", 401);
  }
  if (!res.ok) {
    const text = await res.text();
    let message = "";
    try {
      message = (JSON.parse(text) as { message?: string }).message ?? "";
    } catch {
      message = res.status === 403 ? "Your account doesn't have permission to do this." : text.trim();
    }
    throw new ApiError(message || `The server answered with an error (${res.status}).`, res.status);
  }
  return res;
}

async function call<R>(method: string, path: string, body?: unknown, opened?: string): Promise<R> {
  return (await send(method, path, body, opened)).json() as Promise<R>;
}

const crud = <V extends { id: number }>(path: string) => ({
  list: async () => (await call<V[] | null>("GET", `/${path}/`)) ?? [],
  get: (id: number) => call<V>("GET", `/${path}/${id}`),
  /** With modified_date, the server refuses if someone else saved it in the meantime. */
  save: ({ modified_date, ...v }: Omit<V, "id" | "modified_date"> & { id?: number; modified_date?: string }) =>
    v.id ? call<V>("PUT", `/${path}/${v.id}`, v, modified_date) : call<V>("POST", `/${path}/`, v),
  remove: (id: number) => call<unknown>("DELETE", `/${path}/${id}`),
});

export interface TestEmail extends T.Person {
  template: { name?: string };
  page?: { name: string };
  url: string;
  smtp: Partial<T.Profile>;
}

export const api = {
  templates: crud<T.Template>("templates"),
  pages: crud<T.Page>("pages"),
  profiles: {
    ...crud<T.Profile>("smtp"),
    /** Returns the page on which the owner of the account allows sending. */
    connect: async (id: number, redirect_url: string) => (await call<{ url: string }>("POST", `/smtp/${id}/connect`, { redirect_url })).url,
  },
  groups: {
    ...crud<T.Group>("groups"),
    summary: async () => (await call<{ groups: T.GroupSummary[] | null }>("GET", "/groups/summary")).groups ?? [],
  },
  campaigns: {
    summary: async () => (await call<{ campaigns: T.CampaignSummary[] | null }>("GET", "/campaigns/summary")).campaigns ?? [],
    active: () => call<T.ActiveCampaign[]>("GET", "/campaigns/active"),
    results: (id: number) => call<T.CampaignResults>("GET", `/campaigns/${id}/results`),
    config: (id: number) => call<T.ConfigHistory>("GET", `/campaigns/${id}/config`),
    update: (id: number, change: object) => call<T.ConfigHistory>("PUT", `/campaigns/${id}/config`, change),
    create: (c: object) => call<{ id: number }>("POST", "/campaigns/", c),
    complete: (id: number) => call<unknown>("GET", `/campaigns/${id}/complete`),
    resume: (id: number, o: object) => call<{ data: { queued: number } }>("POST", `/campaigns/${id}/resume`, o),
    remove: (id: number) => call<unknown>("DELETE", `/campaigns/${id}`),
    groups: (id: number) => call<T.CampaignGroup[]>("GET", `/campaigns/${id}/groups`),
    removePersonalData: (id: number, groups: number[]) => call<unknown>("POST", `/campaigns/${id}/remove-personal-data`, { groups }),
    report: (id: number, rid: string) => call<unknown>("POST", `/campaigns/${id}/results/${rid}/report`),
    passwords: (id: number, code: string) => call<{ passwords: Passwords; locked: number }>("POST", `/campaigns/${id}/passwords`, { code }),
    smsExport: async (id: number) => {
      const res = await send("GET", `/campaigns/${id}/sms-export`);
      const name = res.headers.get("Content-Disposition")?.match(/filename="([^"]+)"/)?.[1];
      return { blob: await res.blob(), name: name ?? `sms-${id}.csv` };
    },
  },
  users: {
    list: async () => (await call<T.User[] | null>("GET", "/users/")) ?? [],
    save: (u: { id?: number; username: string; password: string; role: string; password_change_required: boolean; account_locked: boolean }) => (u.id ? call<T.User>("PUT", `/users/${u.id}`, u) : call<T.User>("POST", "/users/", u)),
    remove: (id: number) => call<unknown>("DELETE", `/users/${id}`),
    turnOffTwoFactor: (id: number) => call<unknown>("DELETE", `/users/${id}/two_factor`),
  },
  webhooks: {
    ...crud<T.Webhook>("webhooks"),
    ping: (id: number) => call<unknown>("POST", `/webhooks/${id}/validate`, {}),
  },
  imap: {
    get: async () => (await call<T.Imap[] | null>("GET", "/imap/"))?.[0],
    save: (i: T.Imap) => call<unknown>("POST", "/imap/", i),
    connect: async (redirect_url: string) => (await call<{ url: string }>("POST", "/imap/connect", { redirect_url })).url,
    validate: (i: T.Imap) => call<{ success: boolean; message: string }>("POST", "/imap/validate", i),
  },
  importEmail: (content: string, convert_links: boolean) =>
    call<{ text: string; html: string; subject: string }>("POST", "/import/email", { content, convert_links }),
  importSite: (url: string) => call<{ html: string }>("POST", "/import/site", { url, include_resources: false }),
  preview: (p: object) =>
    call<{ from: string; to: string; subject: string; text: string; html: string; url: string }>("POST", "/util/preview", p),
  sendTest: (t: TestEmail) => call<unknown>("POST", "/util/send_test_email", t),
  resetKey: () => call<{ message: string; data: string }>("POST", "/reset", {}),
};

/** Posts a form to one of the session based pages, such as /settings. */
export async function postForm(path: string, fields: Record<string, string>): Promise<Response> {
  return fetch(path, { method: "POST", body: new URLSearchParams(fields) });
}
