// Builds the admin panel into ../static/ui. The output is committed, so
// running the server needs neither Node nor this step.
import * as esbuild from "esbuild";
import { existsSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = dirname(fileURLToPath(import.meta.url));
const outdir = join(root, "..", "static", "ui");
const watch = process.argv.includes("--watch");

const options = {
  absWorkingDir: root,
  entryPoints: ["src/app.tsx", "src/auth.ts", "src/theme.ts", "src/app.css"],
  outdir,
  bundle: true,
  splitting: true,
  format: "esm",
  target: "es2022",
  minify: !watch,
  jsx: "automatic",
  jsxImportSource: "preact",
  loader: { ".svg": "text", ".woff2": "file" },
  entryNames: "[name]",
  chunkNames: "chunks/[name]-[hash]",
  assetNames: "assets/[name]-[hash]",
  legalComments: "none",
  metafile: true,
};

// Collects the licenses of the packages that ended up in the bundle.
function licenses(metafile) {
  const packages = new Set();
  for (const input of Object.keys(metafile.inputs)) {
    const m = input.match(/node_modules\/((?:@[^/]+\/)?[^/]+)\//);
    if (m) packages.add(m[1]);
  }
  return [...packages].sort().map((name) => {
    const dir = join(root, "node_modules", name);
    const pkg = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
    const file = existsSync(dir) && readdirSync(dir).find((f) => /^(licen[cs]e|copying)/i.test(f));
    const text = file ? readFileSync(join(dir, file), "utf8").trim() : `License: ${pkg.license}`;
    return `${name} ${pkg.version} (${pkg.license})\n\n${text}\n`;
  }).join(`\n${"-".repeat(72)}\n\n`);
}

if (watch) {
  const ctx = await esbuild.context(options);
  await ctx.watch();
  console.log("watching for changes");
} else {
  rmSync(outdir, { recursive: true, force: true });
  const result = await esbuild.build(options);
  writeFileSync(join(outdir, "LICENSES.txt"), licenses(result.metafile));
  for (const [file, out] of Object.entries(result.metafile.outputs)) {
    if (out.entryPoint || out.bytes > 100_000) console.log(`${(out.bytes / 1024).toFixed(0).padStart(5)} kB  ${file}`);
  }
}
