import { createHash } from "node:crypto";
import { mkdir, readFile, rename, rm, writeFile, chmod } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const packageJson = JSON.parse(await readFile(path.join(root, "package.json"), "utf8"));
const isTermux = process.platform === "android" || Boolean(process.env.TERMUX_VERSION || process.env.PREFIX?.includes("com.termux"));
const platformMap = { linux: isTermux ? "android" : "linux", win32: "windows", darwin: "darwin", android: "android" };
const archMap = { x64: "amd64", arm64: "arm64" };
const goos = platformMap[process.platform];
const goarch = archMap[process.arch];

if (!goos || !goarch) {
  console.error(`CheeseX Node does not provide a binary for ${process.platform}/${process.arch} yet.`);
  process.exit(1);
}

const ext = process.platform === "win32" ? ".exe" : "";
const asset = `cheesex-node-${goos}-${goarch}${ext}`;
const base = `https://github.com/Reaccionador2Jeje/CheeseX/releases/download/v${packageJson.version}`;
const binaryUrl = `${base}/${asset}`;
const checksumUrl = `${binaryUrl}.sha256`;
const vendorDir = path.join(root, "vendor");
const destination = path.join(vendorDir, asset);
const temporary = `${destination}.download`;

async function download(url) {
  const response = await fetch(url, { redirect: "follow", signal: AbortSignal.timeout(120000) });
  if (!response.ok) throw new Error(`HTTP ${response.status} downloading ${url}`);
  return Buffer.from(await response.arrayBuffer());
}

try {
  await mkdir(vendorDir, { recursive: true });
  console.log(`CheeseX: downloading native node ${packageJson.version} for ${goos}/${goarch}...`);
  const [binary, checksumFile] = await Promise.all([download(binaryUrl), download(checksumUrl)]);
  const expected = checksumFile.toString("utf8").trim().split(/\s+/)[0].toLowerCase();
  const actual = createHash("sha256").update(binary).digest("hex");
  if (!/^[a-f0-9]{64}$/.test(expected) || actual !== expected) throw new Error("SHA-256 verification failed.");
  await writeFile(temporary, binary, { mode: 0o755 });
  if (process.platform !== "win32") await chmod(temporary, 0o755);
  await rename(temporary, destination);
  console.log("CheeseX Node installed and SHA-256 verified.");
} catch (error) {
  await rm(temporary, { force: true }).catch(() => {});
  console.error(`CheeseX Node installation failed: ${error.message}`);
  console.error(`Expected assets: ${base}`);
  console.error("Publish the matching GitHub Release, then retry npm install.");
  process.exit(1);
}
