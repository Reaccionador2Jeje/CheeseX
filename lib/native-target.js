const archMap = Object.freeze({ x64: "amd64", arm64: "arm64" });

export function resolveNativeTarget(platform, arch, env = {}) {
  const isTermux = platform === "android" ||
    (platform === "linux" && Boolean(
      env.TERMUX_VERSION || env.PREFIX?.includes("com.termux")
    ));

  const platformMap = {
    linux: isTermux ? "android" : "linux",
    win32: "windows",
    darwin: "darwin",
    android: "android"
  };

  const targetPlatform = platformMap[platform];
  const targetArch = archMap[arch];

  if (!targetPlatform || !targetArch) return null;
  if (targetPlatform === "android" && targetArch !== "arm64") return null;

  return { platform: targetPlatform, arch: targetArch };
}
