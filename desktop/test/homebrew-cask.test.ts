import assert from 'node:assert/strict'
import test from 'node:test'
import { renderHomebrewCask } from '../scripts/render-homebrew-cask.ts'

test('renderHomebrewCask renders Homebrew-compliant macOS and Linux stanzas with livecheck for stable releases', () => {
  const macSha = 'a'.repeat(64)
  const linuxAmdSha = 'b'.repeat(64)
  const linuxArmSha = 'c'.repeat(64)

  const cask = renderHomebrewCask({
    version: 'v0.9.0',
    macArm64DmgSha256: macSha,
    linuxAmd64TarSha256: linuxAmdSha,
    linuxArm64TarSha256: linuxArmSha,
  })

  assert.match(cask, /cask "otel-desktop-viewer" do/)
  assert.match(cask, /version "0\.9\.0"/)
  assert.match(cask, /sha256 arm:\s+"a{64}",/)
  assert.match(cask, /arm64_linux:\s+"c{64}",/)
  assert.match(cask, /x86_64_linux:\s+"b{64}"/)
  assert.match(cask, /livecheck do/)
  assert.match(
    cask,
    /url "https:\/\/github\.com\/CtrlSpice\/otel-desktop-viewer\/releases\/download\/v#\{version\}\/OTel-Desktop-Viewer-#\{version\}-mac-arm64\.dmg"/
  )
  assert.match(cask, /app "OTel Desktop Viewer\.app"/)
  assert.match(
    cask,
    /binary "#\{appdir\}\/OTel Desktop Viewer\.app\/Contents\/Resources\/otel-desktop-viewer"/
  )
  assert.match(cask, /uninstall quit: "com\.ctrlspice\.otel-desktop-viewer"/)
  assert.match(cask, /zap trash: \[/)
  assert.match(cask, /arch arm: "arm64", intel: "amd64"/)
  assert.match(
    cask,
    /desc "Friendly OpenTelemetry desktop app for traces, metrics, logs, and evals"/
  )
  assert.match(cask, /otel-desktop-viewer_homebrew_linux_#\{arch\}\.tar\.gz/)
})

test('renderHomebrewCask omits livecheck on prerelease versions and rejects malformed inputs', () => {
  const rc = renderHomebrewCask({
    version: 'v0.9.0-rc.1',
    macArm64DmgSha256: 'a'.repeat(64),
    linuxAmd64TarSha256: 'b'.repeat(64),
    linuxArm64TarSha256: 'c'.repeat(64),
  })
  assert.doesNotMatch(rc, /livecheck do/)

  assert.throws(
    () =>
      renderHomebrewCask({
        version: 'bad',
        macArm64DmgSha256: 'a'.repeat(64),
        linuxAmd64TarSha256: 'b'.repeat(64),
        linuxArm64TarSha256: 'c'.repeat(64),
      }),
    /Invalid release version/
  )
  assert.throws(
    () =>
      renderHomebrewCask({
        version: '0.9.0',
        macArm64DmgSha256: 'short',
        linuxAmd64TarSha256: 'b'.repeat(64),
        linuxArm64TarSha256: 'c'.repeat(64),
      }),
    /Invalid SHA-256/
  )
})
