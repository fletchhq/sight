// Builds richtext/editor/dist from src/. Maintainers only: Sight users get
// the committed, embedded output and never run Node.
//
//   npm ci && npm run typecheck && npm run build
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";
import * as esbuild from "esbuild";
import { alias } from "./aliases.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const dist = resolve(here, "../dist");
const name = "sight-richtext.min";
const budget = { js: 125 * 1024, css: 8 * 1024 };
const forbidden = [/\beval\s*\(/, /\bnew\s+Function\b/, /setAttribute\(\s*["']style["']/];

for (const f of readdirSync(dist)) {
  if (f.startsWith(name) || f === "THIRD_PARTY_LICENSES.txt" || f === "MANIFEST.json") rmSync(join(dist, f));
}

const result = await esbuild.build({
  absWorkingDir: here,
  entryPoints: { [name]: "src/index.ts" },
  outdir: dist,
  bundle: true,
  format: "iife",
  target: "es2020",
  platform: "browser",
  minify: true,
  legalComments: "linked",
  sourcemap: false,
  charset: "ascii",
  metafile: true,
  alias,
  logLevel: "warning",
});

// THIRD_PARTY_LICENSES.txt lists every npm package that reached the bundle,
// with its version and license text, in a stable order.
const pkgs = new Map();
for (const input of Object.keys(result.metafile.inputs)) {
  const m = /node_modules\/((?:@[^/]+\/)?[^/]+)\//.exec(input);
  if (m) pkgs.set(m[1], join(here, "node_modules", m[1]));
}
const notices = [...pkgs.keys()].sort().map((pkg) => {
  const dir = pkgs.get(pkg);
  const meta = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
  const file = readdirSync(dir).find((f) => /^(licen[cs]e|copying)([-.][a-z0-9.-]*)?$/i.test(f));
  if (!file) throw new Error(`${pkg}: no license file`);
  const text = readFileSync(join(dir, file), "utf8").trim();
  return `${pkg}@${meta.version} (${meta.license})\n${"-".repeat(72)}\n${text}\n`;
});
writeFileSync(
  join(dist, "THIRD_PARTY_LICENSES.txt"),
  "Third-party software bundled in sight-richtext.min.js and sight-richtext.min.css.\n\n" +
    notices.join("\n"),
);

const lock = JSON.parse(readFileSync(join(here, "package-lock.json"), "utf8"));
const versions = Object.fromEntries(
  Object.entries(lock.packages)
    .filter(([p]) => p.startsWith("node_modules/") && !p.slice(13).includes("node_modules/"))
    .map(([p, v]) => [p.slice(13), v.version])
    .filter(([p]) => pkgs.has(p) || p === "esbuild" || p === "typescript"),
);

const files = {};
let failed = false;
for (const f of readdirSync(dist).sort()) {
  if (f === "MANIFEST.json") continue;
  const body = readFileSync(join(dist, f));
  const gz = gzipSync(body, { level: 9 }).length;
  files[f] = { bytes: body.length, gzip: gz, sha256: createHash("sha256").update(body).digest("hex") };
  if (f.endsWith(".js")) {
    const text = body.toString("utf8");
    for (const re of forbidden) {
      if (re.test(text)) {
        console.error(`${f}: contains ${re}`);
        failed = true;
      }
    }
  }
  const limit = f.endsWith(".js") ? budget.js : f.endsWith(".css") ? budget.css : 0;
  if (limit && gz > limit) {
    console.error(`${f}: ${gz} bytes gzipped, budget ${limit}`);
    failed = true;
  }
}
writeFileSync(join(dist, "MANIFEST.json"), JSON.stringify({ packages: versions, files }, null, 2) + "\n");

for (const [f, s] of Object.entries(files)) {
  console.log(`${relative(here, join(dist, f))}: ${s.bytes} B, ${s.gzip} B gzip`);
}
if (existsSync(join(dist, `${name}.js.LEGAL.txt`))) console.log("legal comments linked");
if (failed) process.exit(1);
