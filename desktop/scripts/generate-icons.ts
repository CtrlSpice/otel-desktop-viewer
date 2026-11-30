import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { deflateSync } from 'node:zlib'

const desktopDir = path.resolve(import.meta.dirname, '..')
const repoRoot = path.resolve(desktopDir, '..')
const spritePath = path.join(
  repoRoot,
  'desktopexporter',
  'internal',
  'frontend',
  'src',
  'assets',
  'images',
  'lulu-pixel.txt'
)
const buildDir = path.join(desktopDir, 'build')
const iconsDir = path.join(buildDir, 'icons')

type RgbaColor = readonly [number, number, number, number]

const SPRITE_PALETTE = new Map<string, RgbaColor>([
  ['o', [0x9b, 0x33, 0x4e, 0xff]],
  ['e', [0x9b, 0x33, 0x4e, 0xff]],
  ['s', [0xe8, 0xac, 0xb0, 0xff]],
  ['b', [0xe6, 0xc0, 0xbd, 0xff]],
  ['g', [0xed, 0x7d, 0x93, 0xff]],
  ['G', [0xd9, 0x6b, 0x82, 0xff]],
  ['w', [0xff, 0xe5, 0xed, 0xff]],
])

const TILE_FILL: readonly [number, number, number] = [0x21, 0x1f, 0x1d]
const TILE_BORDER: readonly [number, number, number] = [0x35, 0x32, 0x30]
const PNG_SIGNATURE = Buffer.from([
  0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
])

const CRC_TABLE = (() => {
  const table = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    }
    table[n] = c >>> 0
  }
  return table
})()

function crc32(buf: Buffer): number {
  let c = 0xffffffff
  for (let i = 0; i < buf.length; i++) {
    const byte = buf[i] ?? 0
    const entry = CRC_TABLE[(c ^ byte) & 0xff] ?? 0
    c = (entry ^ (c >>> 8)) >>> 0
  }
  return (c ^ 0xffffffff) >>> 0
}

function makePngChunk(type: string, data: Buffer): Buffer {
  const typeBuf = Buffer.from(type, 'ascii')
  const crcInput = Buffer.concat([typeBuf, data])
  const lengthBuf = Buffer.alloc(4)
  lengthBuf.writeUInt32BE(data.length, 0)
  const crcBuf = Buffer.alloc(4)
  crcBuf.writeUInt32BE(crc32(crcInput), 0)
  return Buffer.concat([lengthBuf, crcInput, crcBuf])
}

function encodePng(width: number, height: number, rgba: Uint8Array): Buffer {
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr.writeUInt8(8, 8)
  ihdr.writeUInt8(6, 9)
  ihdr.writeUInt8(0, 10)
  ihdr.writeUInt8(0, 11)
  ihdr.writeUInt8(0, 12)

  const stride = width * 4
  const scanlines = Buffer.alloc((stride + 1) * height)
  for (let y = 0; y < height; y++) {
    const rowStart = y * (stride + 1)
    scanlines[rowStart] = 0
    const srcStart = y * stride
    for (let i = 0; i < stride; i++) {
      scanlines[rowStart + 1 + i] = rgba[srcStart + i] ?? 0
    }
  }

  const idatData = deflateSync(scanlines, { level: 9 })
  return Buffer.concat([
    PNG_SIGNATURE,
    makePngChunk('IHDR', ihdr),
    makePngChunk('IDAT', idatData),
    makePngChunk('IEND', Buffer.alloc(0)),
  ])
}

function loadTrimmedSprite(rawText: string): string[] {
  const lines = rawText
    .trimEnd()
    .split(/\r?\n/)
    .map(line => line.trimEnd())
  let firstNonEmpty = -1
  let lastNonEmpty = -1
  for (let y = 0; y < lines.length; y++) {
    const line = lines[y] ?? ''
    if (/[^.]/.test(line)) {
      if (firstNonEmpty === -1) {
        firstNonEmpty = y
      }
      lastNonEmpty = y
    }
  }
  if (firstNonEmpty === -1) {
    throw new Error('Pixel Lulu sprite file contains no non-empty rows.')
  }
  return lines.slice(firstNonEmpty, lastNonEmpty + 1)
}

function signedDistRoundedBox(
  px: number,
  py: number,
  cx: number,
  cy: number,
  halfExtent: number,
  radius: number
): number {
  const dx = Math.abs(px - cx) - (halfExtent - radius)
  const dy = Math.abs(py - cy) - (halfExtent - radius)
  const outX = Math.max(dx, 0)
  const outY = Math.max(dy, 0)
  const outDist = Math.hypot(outX, outY)
  const inDist = Math.min(Math.max(dx, dy), 0)
  return outDist + inDist - radius
}

function renderPixelIconPng(
  size: number,
  spriteRows: readonly string[]
): Buffer {
  const rgba = new Uint8Array(size * size * 4)
  const spriteHeight = spriteRows.length
  const spriteWidth = spriteRows[0]?.length ?? 32

  const inset = size >= 64 ? Math.round(size * 0.095) : 0
  const tileSize = size - inset * 2
  const radius = tileSize * 0.2237
  const halfExtent = tileSize / 2
  const center = size / 2
  const borderWidth = size >= 64 ? Math.max(1, size / 256) : 0

  // 4x4 subpixel sampling gives smooth rounded corners without softening the pixel sprite.
  const subSamples = 4
  const invTotal = 1 / (subSamples * subSamples)

  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      let insideCount = 0
      let borderCount = 0
      for (let sy = 0; sy < subSamples; sy++) {
        const py = y + (sy + 0.5) / subSamples
        for (let sx = 0; sx < subSamples; sx++) {
          const px = x + (sx + 0.5) / subSamples
          const dist = signedDistRoundedBox(
            px,
            py,
            center,
            center,
            halfExtent,
            radius
          )
          if (dist <= 0) {
            insideCount++
            if (borderWidth > 0 && dist >= -borderWidth) {
              borderCount++
            }
          }
        }
      }

      if (insideCount === 0) {
        continue
      }

      const alpha = Math.round(255 * insideCount * invTotal)
      const borderMix = borderCount / insideCount
      const r = Math.round(
        TILE_FILL[0] * (1 - borderMix) + TILE_BORDER[0] * borderMix
      )
      const g = Math.round(
        TILE_FILL[1] * (1 - borderMix) + TILE_BORDER[1] * borderMix
      )
      const b = Math.round(
        TILE_FILL[2] * (1 - borderMix) + TILE_BORDER[2] * borderMix
      )

      const offset = (y * size + x) * 4
      rgba[offset] = r
      rgba[offset + 1] = g
      rgba[offset + 2] = b
      rgba[offset + 3] = alpha
    }
  }

  const targetDrawWidth =
    size >= 48
      ? Math.max(1, Math.floor((tileSize * 0.82) / spriteWidth)) * spriteWidth
      : Math.round(tileSize * 0.84)
  const targetDrawHeight = Math.round(
    (targetDrawWidth * spriteHeight) / spriteWidth
  )
  const startX = Math.floor((size - targetDrawWidth) / 2)
  const startY = Math.floor((size - targetDrawHeight) / 2)

  for (let dy = 0; dy < targetDrawHeight; dy++) {
    const sy = Math.min(
      spriteHeight - 1,
      Math.floor((dy * spriteHeight) / targetDrawHeight)
    )
    const row = spriteRows[sy] ?? ''
    for (let dx = 0; dx < targetDrawWidth; dx++) {
      const sx = Math.min(
        spriteWidth - 1,
        Math.floor((dx * spriteWidth) / targetDrawWidth)
      )
      const ch = row[sx]
      if (!ch || ch === '.') {
        continue
      }
      const color = SPRITE_PALETTE.get(ch)
      if (!color) {
        continue
      }
      const x = startX + dx
      const y = startY + dy
      if (x < 0 || x >= size || y < 0 || y >= size) {
        continue
      }
      const offset = (y * size + x) * 4
      rgba[offset] = color[0]
      rgba[offset + 1] = color[1]
      rgba[offset + 2] = color[2]
      rgba[offset + 3] = color[3]
    }
  }

  return encodePng(size, size, rgba)
}

function buildIcoFromPngs(
  entries: ReadonlyArray<{ size: number; png: Buffer }>
): Buffer {
  const headerSize = 6
  const dirEntrySize = 16
  const count = entries.length
  let dataOffset = headerSize + count * dirEntrySize

  const header = Buffer.alloc(headerSize)
  header.writeUInt16LE(0, 0)
  header.writeUInt16LE(1, 2)
  header.writeUInt16LE(count, 4)

  const dirBuffers: Buffer[] = []
  for (const entry of entries) {
    const dir = Buffer.alloc(dirEntrySize)
    dir.writeUInt8(entry.size >= 256 ? 0 : entry.size, 0)
    dir.writeUInt8(entry.size >= 256 ? 0 : entry.size, 1)
    dir.writeUInt8(0, 2)
    dir.writeUInt8(0, 3)
    dir.writeUInt16LE(1, 4)
    dir.writeUInt16LE(32, 6)
    dir.writeUInt32LE(entry.png.length, 8)
    dir.writeUInt32LE(dataOffset, 12)
    dirBuffers.push(dir)
    dataOffset += entry.png.length
  }

  return Buffer.concat([header, ...dirBuffers, ...entries.map(e => e.png)])
}

function buildIcnsFromPngs(
  chunks: ReadonlyArray<{ osType: string; png: Buffer }>
): Buffer {
  const encodedChunks = chunks.map(({ osType, png }) => {
    const chunkHeader = Buffer.alloc(8)
    chunkHeader.write(osType, 0, 4, 'ascii')
    chunkHeader.writeUInt32BE(8 + png.length, 4)
    return Buffer.concat([chunkHeader, png])
  })
  const bodyLength = encodedChunks.reduce((sum, buf) => sum + buf.length, 0)
  const fileHeader = Buffer.alloc(8)
  fileHeader.write('icns', 0, 4, 'ascii')
  fileHeader.writeUInt32BE(8 + bodyLength, 4)
  return Buffer.concat([fileHeader, ...encodedChunks])
}

function requirePng(pngBySize: Map<number, Buffer>, size: number): Buffer {
  const png = pngBySize.get(size)
  if (!png) {
    throw new Error(`Missing icon buffer for ${size}x${size}.`)
  }
  return png
}

function main(): void {
  const spriteRows = loadTrimmedSprite(readFileSync(spritePath, 'utf8'))

  rmSync(iconsDir, { recursive: true, force: true })
  rmSync(path.join(buildDir, 'icon.icns'), { force: true })
  rmSync(path.join(buildDir, 'icon.ico'), { force: true })
  mkdirSync(iconsDir, { recursive: true })

  const sizes = [16, 32, 48, 64, 128, 256, 512, 1024]
  const pngBySize = new Map<number, Buffer>()
  for (const size of sizes) {
    const png = renderPixelIconPng(size, spriteRows)
    pngBySize.set(size, png)
    if (size !== 1024) {
      writeFileSync(path.join(iconsDir, `${size}x${size}.png`), png)
    }
  }

  const icoSizes = [16, 32, 48, 64, 128, 256]
  writeFileSync(
    path.join(buildDir, 'icon.ico'),
    buildIcoFromPngs(
      icoSizes.map(size => ({ size, png: requirePng(pngBySize, size) }))
    )
  )

  const icnsChunks: Array<{ osType: string; png: Buffer }> = [
    { osType: 'icp4', png: requirePng(pngBySize, 16) },
    { osType: 'icp5', png: requirePng(pngBySize, 32) },
    { osType: 'ic11', png: requirePng(pngBySize, 32) },
    { osType: 'ic12', png: requirePng(pngBySize, 64) },
    { osType: 'ic07', png: requirePng(pngBySize, 128) },
    { osType: 'ic13', png: requirePng(pngBySize, 256) },
    { osType: 'ic08', png: requirePng(pngBySize, 256) },
    { osType: 'ic14', png: requirePng(pngBySize, 512) },
    { osType: 'ic09', png: requirePng(pngBySize, 512) },
    { osType: 'ic10', png: requirePng(pngBySize, 1024) },
  ]
  writeFileSync(path.join(buildDir, 'icon.icns'), buildIcnsFromPngs(icnsChunks))

  console.log(
    'Generated pixel Lulu desktop/build/icon.icns, desktop/build/icon.ico, and desktop/build/icons/*.png'
  )
}

if (import.meta.main) {
  main()
}
