import { execFileSync } from "node:child_process";
import {
  copyFileSync,
  cpSync,
  existsSync,
  mkdirSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const frontendDir = resolve(root, "frontend");
const publicDir = resolve(frontendDir, "public");
const vendorDir = resolve(publicDir, "vendor");
const outDir = resolve(frontendDir, "out");
const webDir = resolve(root, "backend/web");

function folderSizeBytes(dir) {
  let total = 0;
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) total += folderSizeBytes(full);
    else total += statSync(full).size;
  }
  return total;
}

mkdirSync(resolve(vendorDir, "prettier"), { recursive: true });
mkdirSync(resolve(vendorDir, "mathjax/output/chtml/fonts"), { recursive: true });
rmSync(resolve(vendorDir, "mathjax/output/chtml/fonts/woff-v2"), {
  recursive: true,
  force: true,
});

for (const [from, to] of [
  ["node_modules/@xterm/xterm/lib/xterm.js", "xterm.js"],
  ["node_modules/@xterm/xterm/css/xterm.css", "xterm.css"],
  ["node_modules/@xterm/addon-fit/lib/addon-fit.js", "addon-fit.js"],
  ["node_modules/prettier/standalone.js", "prettier/standalone.js"],
  ["node_modules/prettier/plugins/markdown.js", "prettier/markdown.js"],
  ["node_modules/prettier/plugins/html.js", "prettier/html.js"],
  ["node_modules/mathjax-full/es5/tex-chtml-full.js", "mathjax/tex-chtml-full.js"],
]) {
  copyFileSync(resolve(frontendDir, from), resolve(vendorDir, to));
}

cpSync(
  resolve(frontendDir, "node_modules/mathjax-full/es5/output/chtml/fonts/woff-v2"),
  resolve(vendorDir, "mathjax/output/chtml/fonts/woff-v2"),
  { recursive: true },
);

const mathjaxBytes = folderSizeBytes(resolve(vendorDir, "mathjax"));
if (mathjaxBytes > 2.5 * 1024 * 1024) {
  throw new Error(`Trimmed MathJax exceeds 2.5 MiB budget: ${mathjaxBytes} bytes`);
}

const isWindows = process.platform === "win32";
const npmExec = isWindows ? "npm.cmd" : "npm";
execFileSync(npmExec, ["run", "build"], {
  cwd: frontendDir,
  stdio: "inherit",
  shell: isWindows,
  env: { ...process.env, NODE_ENV: "production" },
});

if (!existsSync(resolve(outDir, "index.html"))) {
  throw new Error("Next.js export did not produce frontend/out/index.html");
}

mkdirSync(webDir, { recursive: true });
for (const entry of readdirSync(webDir)) {
  if (entry === ".gitkeep") continue;
  rmSync(join(webDir, entry), { recursive: true, force: true });
}
cpSync(outDir, webDir, { recursive: true });
copyFileSync(resolve(publicDir, "boot.html"), resolve(webDir, "boot.html"));
copyFileSync(resolve(publicDir, "brand.svg"), resolve(webDir, "brand.svg"));
writeFileSync(resolve(webDir, ".gitkeep"), "");

for (const required of ["index.html", "boot.html", "brand.svg", "_next", "vendor/mathjax/tex-chtml-full.js"]) {
  if (!existsSync(resolve(webDir, required))) {
    throw new Error(`Missing required exported asset in backend/web/${required}`);
  }
}

console.log(
  `Built Next.js static export into backend/web/ (MathJax: ${(mathjaxBytes / (1024 * 1024)).toFixed(2)} MiB).`,
);
