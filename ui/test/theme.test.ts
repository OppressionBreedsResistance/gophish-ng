// Every theme has to stay readable (WCAG 2.2): 4.5:1 for text, 3:1 for controls, the focus and charts.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const css = readFileSync(new URL("../src/app.css", import.meta.url), "utf8");

function variables(selector: string): Record<string, string> {
  const start = css.indexOf(`\n${selector} {`);
  if (start === -1) return {};
  return Object.fromEntries([...css.slice(start, css.indexOf("\n}", start)).matchAll(/--([\w-]+):\s*([^;]+);/g)].map((m) => [m[1]!, m[2]!]));
}
const base = variables(":root");
const side = (n: 1 | 2) => Object.fromEntries(Object.entries(base).map(([k, v]) => [k, v.replace(/^light-dark\((#\w+), (#\w+)\)$/, `$${n}`)]));
const red = variables(':root[data-theme="red"]');
const themes: Record<string, Record<string, string>> = { light: side(1), dark: side(2), red: { ...side(1), ...red } };

function luminance(hex: string): number {
  assert.match(hex, /^#([0-9a-f]{3}|[0-9a-f]{6})$/i);
  const long = hex.length === 4 ? hex.replace(/[0-9a-f]/gi, "$&$&") : hex;
  const [r, g, b] = [1, 3, 5].map((i) => parseInt(long.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
}
function contrast(a: string, b: string): number {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (high! + 0.05) / (low! + 0.05);
}

const TEXT: [string, string][] = [
  ["ink ink-2 ink-3 accent", "bg surface raised accent-soft"], ["ink accent", "ok-soft warn-soft bad-soft"], ["on-accent", "accent accent-strong"],
  ["bad", "bg surface raised bad-soft"], ["warn", "surface"], ["code-tag code-value", "surface"],
  ["side-ink side-ink-2 side-strong", "side"], ["side-strong", "side-hover side-active"], ["side-logo side-strong", "side-top"],
];
const SHAPES: [string, string][] = [
  ["field", "bg surface raised"], ["mark", "surface accent-soft"], ["ok warn bad", "surface"], ["ok", "ok-soft"], ["warn", "warn-soft"], ["side-accent", "side side-top"],
];

for (const [name, theme] of Object.entries(themes)) {
  test(`the ${name} theme is readable`, () => {
    const low = new Set<string>();
    for (const [pairs, least] of [[TEXT, 4.5], [SHAPES, 3]] as const) {
      for (const [fronts, backs] of pairs) for (const f of fronts.split(" ")) for (const b of backs.split(" ")) {
        const [front, back] = [theme[f], theme[b]];
        if (!front || !back) low.add(`${front ? b : f} is missing`);
        else if (contrast(front, back) < least) low.add(`${f} on ${b}: ${contrast(front, back).toFixed(2)}, at least ${least} is needed`);
      }
    }
    assert.deepEqual([...low], []);
  });
}

test("the red theme sets its own colours", () => {
  assert.notEqual(red.accent, undefined);
  assert.deepEqual(Object.keys(red).filter((k) => !(k in base)), []);
});
