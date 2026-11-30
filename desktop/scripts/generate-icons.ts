import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

const desktopDir = path.resolve(import.meta.dirname, "..");
const repoRoot = path.resolve(desktopDir, "..");
const sourcePng = path.join(repoRoot, "assets", "lulu", "lulu.png");
const buildDir = path.join(desktopDir, "build");
const iconsDir = path.join(buildDir, "icons");

function resizePng(size: number, outPath: string): void {
  execFileSync(
    "sips",
    [
      "-s",
      "format",
      "png",
      "-s",
      "dpiWidth",
      "72",
      "-s",
      "dpiHeight",
      "72",
      "-z",
      String(size),
      String(size),
      sourcePng,
      "--out",
      outPath,
    ],
    { stdio: "ignore" },
  );
}

function buildIcoFromPngs(
  entries: ReadonlyArray<{ size: number; png: Buffer }>,
): Buffer {
  const headerSize = 6;
  const dirEntrySize = 16;
  const count = entries.length;
  let dataOffset = headerSize + count * dirEntrySize;

  const header = Buffer.alloc(headerSize);
  header.writeUInt16LE(0, 0);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(count, 4);

  const dirBuffers: Buffer[] = [];
  for (const entry of entries) {
    const dir = Buffer.alloc(dirEntrySize);
    dir.writeUInt8(entry.size >= 256 ? 0 : entry.size, 0);
    dir.writeUInt8(entry.size >= 256 ? 0 : entry.size, 1);
    dir.writeUInt8(0, 2);
    dir.writeUInt8(0, 3);
    dir.writeUInt16LE(1, 4);
    dir.writeUInt16LE(32, 6);
    dir.writeUInt32LE(entry.png.length, 8);
    dir.writeUInt32LE(dataOffset, 12);
    dirBuffers.push(dir);
    dataOffset += entry.png.length;
  }

  return Buffer.concat([header, ...dirBuffers, ...entries.map((e) => e.png)]);
}

function buildIcnsFromPngs(
  chunks: ReadonlyArray<{ osType: string; png: Buffer }>,
): Buffer {
  const encodedChunks = chunks.map(({ osType, png }) => {
    const chunkHeader = Buffer.alloc(8);
    chunkHeader.write(osType, 0, 4, "ascii");
    chunkHeader.writeUInt32BE(8 + png.length, 4);
    return Buffer.concat([chunkHeader, png]);
  });
  const bodyLength = encodedChunks.reduce((sum, buf) => sum + buf.length, 0);
  const fileHeader = Buffer.alloc(8);
  fileHeader.write("icns", 0, 4, "ascii");
  fileHeader.writeUInt32BE(8 + bodyLength, 4);
  return Buffer.concat([fileHeader, ...encodedChunks]);
}

function main(): void {
  if (process.platform !== "darwin") {
    throw new Error(
      "generate-icons.ts uses macOS sips to regenerate desktop/build icons.",
    );
  }

  rmSync(buildDir, { recursive: true, force: true });
  mkdirSync(iconsDir, { recursive: true });

  const sizes = [16, 32, 48, 64, 128, 256, 512, 1024];
  const pngBySize = new Map<number, Buffer>();
  for (const size of sizes) {
    const outPath =
      size === 1024
        ? path.join(buildDir, "tmp-1024.png")
        : path.join(iconsDir, `${size}x${size}.png`);
    resizePng(size, outPath);
    pngBySize.set(size, readFileSync(outPath));
    if (size === 1024) {
      rmSync(outPath, { force: true });
    }
  }

  const icoSizes = [16, 32, 48, 64, 128, 256];
  writeFileSync(
    path.join(buildDir, "icon.ico"),
    buildIcoFromPngs(
      icoSizes.map((size) => ({ size, png: pngBySize.get(size)! })),
    ),
  );

  const icnsChunks: Array<{ osType: string; png: Buffer }> = [
    { osType: "icp4", png: pngBySize.get(16)! },
    { osType: "icp5", png: pngBySize.get(32)! },
    { osType: "ic11", png: pngBySize.get(32)! },
    { osType: "ic12", png: pngBySize.get(64)! },
    { osType: "ic07", png: pngBySize.get(128)! },
    { osType: "ic13", png: pngBySize.get(256)! },
    { osType: "ic08", png: pngBySize.get(256)! },
    { osType: "ic14", png: pngBySize.get(512)! },
    { osType: "ic09", png: pngBySize.get(512)! },
    { osType: "ic10", png: pngBySize.get(1024)! },
  ];
  writeFileSync(
    path.join(buildDir, "icon.icns"),
    buildIcnsFromPngs(icnsChunks),
  );

  console.log(
    "Generated desktop/build/icon.icns, desktop/build/icon.ico, and desktop/build/icons/*.png",
  );
}

main();
