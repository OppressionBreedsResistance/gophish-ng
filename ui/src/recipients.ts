// Everything that decides whether a list of recipients looks right. No DOM
// access, so it can be tested with node alone.
import Papa from "papaparse";
import { unescapeFormula } from "./csv.ts";
import type { Person } from "./types.ts";

export interface Issue {
  /** error: can't be saved. warn: probably a mistake. info: worth a look. */
  level: "error" | "warn" | "info";
  text: string;
  /** Replacement for the email address, when there is an obvious one. */
  fix?: string;
}

const COMMON_DOMAINS = [
  "gmail.com", "googlemail.com", "outlook.com", "hotmail.com", "live.com", "yahoo.com", "icloud.com", "proton.me",
  "protonmail.com", "wp.pl", "onet.pl", "o2.pl", "op.pl", "interia.pl", "interia.eu", "poczta.fm", "tlen.pl", "gazeta.pl",
  "poczta.onet.pl", "vp.pl", "autograf.pl", "me.com", "msn.com", "aol.com", "gmx.com",
];

export const emptyPerson = (): Person => ({ first_name: "", last_name: "", email: "", position: "", phone: "" });

/** Accepts "Jan Nowak <jan@example.com>" as well as a bare address. */
export function cleanEmail(raw: string): string {
  const s = raw.replace(/[\u200b-\u200d\ufeff\u00a0]/g, " ").trim();
  const m = s.match(/<([^<>]*)>\s*$/);
  return (m ? m[1]! : s).trim();
}

const ATOM = "[^\\s@.,;:<>()\\[\\]\\\\\"]+";
const EMAIL = new RegExp(`^${ATOM}(\\.${ATOM})*@${ATOM}(\\.${ATOM})*$`);

export const isValidEmail = (email: string): boolean => EMAIL.test(email);
export const domainOf = (email: string): string => email.slice(email.lastIndexOf("@") + 1).toLowerCase();

/** Edit distance in which swapping two neighbouring letters counts as one. */
export function distance(a: string, b: string): number {
  const d = Array.from({ length: a.length + 1 }, (_, i) => [i, ...Array<number>(b.length).fill(0)]);
  for (let j = 0; j <= b.length; j++) d[0]![j] = j;
  for (let i = 1; i <= a.length; i++) {
    for (let j = 1; j <= b.length; j++) {
      const cost = a[i - 1] === b[j - 1] ? 0 : 1;
      let v = Math.min(d[i - 1]![j]! + 1, d[i]![j - 1]! + 1, d[i - 1]![j - 1]! + cost);
      if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) v = Math.min(v, d[i - 2]![j - 2]! + 1);
      d[i]![j] = v;
    }
  }
  return d[a.length]![b.length]!;
}

/** Returns the issues of every person, in the same order. */
export function checkPeople(people: Person[]): Issue[][] {
  const domains = new Map<string, number>();
  let valid = 0;
  for (const p of people) {
    if (!isValidEmail(p.email)) continue;
    valid++;
    domains.set(domainOf(p.email), (domains.get(domainOf(p.email)) ?? 0) + 1);
  }
  const ranked = [...domains].sort((a, b) => b[1] - a[1]);
  const top = ranked[0];
  const typos = new Map<string, string>();
  for (const [domain, n] of ranked) {
    if (COMMON_DOMAINS.includes(domain)) continue;
    const usual = ranked.filter(([d, m]) => d !== domain && m >= 3 && m >= n * 4).map(([d]) => d);
    const match = [...usual, ...COMMON_DOMAINS].find((d) => {
      const limit = Math.min(d.length, domain.length) >= 8 ? 2 : 1;
      return d.length >= 5 && distance(domain, d) <= limit;
    });
    if (match && n <= 2) typos.set(domain, match);
  }

  const seen = new Map<string, number>();
  return people.map((p, i) => {
    const issues: Issue[] = [];
    const email = p.email;
    if (!email) return [{ level: "error", text: "Email address is missing" }];
    if (!isValidEmail(email)) return [{ level: "error", text: "This is not a valid email address" }];
    const key = email.toLowerCase();
    const first = seen.get(key);
    if (first !== undefined) issues.push({ level: "error", text: `Duplicate of row ${first + 1}` });
    else seen.set(key, i);
    const domain = domainOf(email);
    const typo = typos.get(domain);
    const odd = [...email].find((ch) => ch.charCodeAt(0) > 126);
    if (odd) issues.push({ level: "warn", text: `Contains the unusual character “${odd}”` });
    if (typo) {
      issues.push({ level: "warn", text: `Did you mean ${typo}?`, fix: email.slice(0, email.lastIndexOf("@") + 1) + typo });
    } else if (!domain.includes(".")) {
      issues.push({ level: "warn", text: `The domain “${domain}” has no ending such as .com` });
    } else if (top && valid >= 5 && top[1] >= valid * 0.8 && domain !== top[0]) {
      issues.push({ level: "info", text: `Most addresses use ${top[0]}` });
    }
    return issues;
  });
}

const HEADERS: [keyof Person, RegExp][] = [
  ["first_name", /first[\s_-]*name|^\s*imi[eę]/i],
  ["last_name", /last[\s_-]*name|surname|nazwisko/i],
  ["email", /e-?mail/i],
  ["position", /position|stanowisko|job/i],
  ["phone", /phone|mobile|telefon|kom[oó]rk/i],
];

export interface Import {
  people: Person[];
  /** Headers of columns that are not used. */
  ignored: string[];
  /** Set when the file is damaged, so that people may be missing. */
  problem?: string;
  /** False when the first row held data, so columns had to be guessed. */
  hasHeader: boolean;
}

/** Reads CSV or cells pasted from a spreadsheet; the separator is detected. */
export function parsePeople(text: string): Import {
  const { data: rows, errors } = Papa.parse<string[]>(text.replace(/^\ufeff/, "").trim(), {
    skipEmptyLines: "greedy",
    delimitersToGuess: [",", ";", "\t", "|"],
  });
  const open = errors.find((e) => e.code === "MissingQuotes");
  const problem = open && `A quotation mark is opened in row ${(open.row ?? 0) + 1} but never closed, so everything after it was read as a single cell. Fix it in the file and import it again.`;
  const head = rows[0] ?? [];
  const columns = new Map<keyof Person, number>();
  const ignored: string[] = [];
  // A column that is called just "Email" wins over "Email opt-in".
  const email = head.findIndex((title) => /^\s*(adres\s+)?e-?mail(\s+address)?\s*$/i.test(title));
  if (email !== -1) columns.set("email", email);
  head.forEach((title, i) => {
    if (i === email) return;
    const hit = title.includes("@") ? undefined : HEADERS.find(([key, re]) => re.test(title) && !columns.has(key));
    if (hit) columns.set(hit[0], i);
    else if (title.trim()) ignored.push(title.trim());
  });
  const hasHeader = columns.size > 0;
  if (!hasHeader) {
    const at = head.findIndex((c) => c.includes("@"));
    if (at === -1) return { people: [], ignored: [], hasHeader };
    columns.set("email", at);
  }
  const people = rows.slice(hasHeader ? 1 : 0).map((row) => {
    const p = emptyPerson();
    for (const [key, i] of columns) p[key] = unescapeFormula((row[i] ?? "").trim());
    p.email = cleanEmail(p.email);
    return p;
  });
  return { people, ignored: hasHeader ? ignored : [], hasHeader, ...(problem && { problem }) };
}

/** Decodes a CSV file. Polish Excel saves windows-1250 rather than UTF-8. */
export function decodeFile(buf: ArrayBuffer): string {
  const b = new Uint8Array(buf);
  if (b[0] === 0xff && b[1] === 0xfe) return new TextDecoder("utf-16le").decode(b);
  if (b[0] === 0xfe && b[1] === 0xff) return new TextDecoder("utf-16be").decode(b);
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(b);
  } catch {
    return new TextDecoder("windows-1250").decode(b);
  }
}
