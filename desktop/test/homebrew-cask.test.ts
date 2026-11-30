import assert from "node:assert/strict";
import test from "node:test";
import { renderHomebrewCask } from "../scripts/render-homebrew-cask.ts";

test("renderHomebrewCask renders macOS app + CLI binary and Linux tar.gz binary blocks", () => {
  const macSha = "a".repeat(64);
  const linuxAmdSha = "b".repeat(64);
  const linuxArmSha = "c".repeat(64);

  const cask = renderHomebrewCask({
    version: "v0.9.0",
    macArm64DmgSha256: macSha,
    linuxAmd64TarSha256: linuxAmdSha,
    linuxArm64TarSha256: linuxArmSha,
  });

  assert.match(cask, /cask "otel-desktop-viewer" do/);
  assert.match(cask, /version "0\.9\.0"/);
  assert.match(
    cask,
    /url "https:\/\/github\.com\/CtrlSpice\/otel-desktop-viewer\/releases\/download\/v#\{version\}\/OTel-Desktop-Viewer-#\{version\}-mac-arm64\.dmg"/,
  );
  assert.match(cask, /app "OTel Desktop Viewer\.app"/);
  assert.match(
    cask,
    /binary "#\{appdir\}\/OTel Desktop Viewer\.app\/Contents\/Resources\/otel-desktop-viewer"/,
  );
  assert.match(cask, /otel-desktop-viewer_homebrew_linux_amd64\.tar\.gz/);
  assert.match(cask, /otel-desktop-viewer_homebrew_linux_arm64\.tar\.gz/);
});

test("renderHomebrewCask rejects malformed versions or digests", () => {
  assert.throws(
    () =>
      renderHomebrewCask({
        version: "bad",
        macArm64DmgSha256: "a".repeat(64),
        linuxAmd64TarSha256: "b".repeat(64),
        linuxArm64TarSha256: "c".repeat(64),
      }),
    /Invalid release version/,
  );
  assert.throws(
    () =>
      renderHomebrewCask({
        version: "0.9.0",
        macArm64DmgSha256: "short",
        linuxAmd64TarSha256: "b".repeat(64),
        linuxArm64TarSha256: "c".repeat(64),
      }),
    /Invalid SHA-256/,
  );
});
