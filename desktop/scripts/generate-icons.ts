import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { deflateSync, inflateSync } from 'node:zlib'

const desktopDir = path.resolve(import.meta.dirname, '..')
const repoRoot = path.resolve(desktopDir, '..')
const spritePath = path.join(
  repoRoot,
  'assets',
  'lulu',
  'lulu-telescope-64.png'
)
const buildDir = path.join(desktopDir, 'build')
const iconsDir = path.join(buildDir, 'icons')

interface SpriteImage {
  readonly width: number
  readonly height: number
  readonly rgba: Uint8Array
}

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

function paethPredictor(a: number, b: number, c: number): number {
  const p = a + b - c
  const pa = Math.abs(p - a)
  const pb = Math.abs(p - b)
  const pc = Math.abs(p - c)
  if (pa <= pb && pa <= pc) return a
  if (pb <= pc) return b
  return c
}

function decodePngRgba(pngBuffer: Buffer): SpriteImage {
  if (
    pngBuffer.length < PNG_SIGNATURE.length ||
    !pngBuffer.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE)
  ) {
    throw new Error('Invalid PNG signature in Lulu sprite.')
  }

  let offset = PNG_SIGNATURE.length
  let width = 0
  let height = 0
  let sawIhdr = false
  let sawIend = false
  const idatChunks: Buffer[] = []

  while (offset + 12 <= pngBuffer.length) {
    const length = pngBuffer.readUInt32BE(offset)
    const typeStart = offset + 4
    const dataStart = offset + 8
    const dataEnd = dataStart + length
    const crcEnd = dataEnd + 4
    if (crcEnd > pngBuffer.length) {
      throw new Error('Truncated PNG chunk in Lulu sprite.')
    }

    const type = pngBuffer.toString('ascii', typeStart, dataStart)
    const data = pngBuffer.subarray(dataStart, dataEnd)
    const expectedCrc = pngBuffer.readUInt32BE(dataEnd)
    const actualCrc = crc32(pngBuffer.subarray(typeStart, dataEnd))
    if (actualCrc !== expectedCrc) {
      throw new Error(`Invalid CRC in ${type} chunk of Lulu sprite.`)
    }

    if (type === 'IHDR') {
      if (sawIhdr) {
        throw new Error('Duplicate IHDR chunk in Lulu sprite.')
      }
      if (length !== 13) {
        throw new Error('Invalid IHDR length in Lulu sprite.')
      }
      width = data.readUInt32BE(0)
      height = data.readUInt32BE(4)
      const bitDepth = data[8] ?? 0
      const colorType = data[9] ?? 0
      const compression = data[10] ?? 0
      const filterMethod = data[11] ?? 0
      const interlace = data[12] ?? 0
      if (width === 0 || height === 0) {
        throw new Error('Sprite PNG has empty dimensions.')
      }
      if (
        bitDepth !== 8 ||
        colorType !== 6 ||
        compression !== 0 ||
        filterMethod !== 0 ||
        interlace !== 0
      ) {
        throw new Error(
          `Unsupported PNG format in Lulu sprite (depth=${bitDepth}, color=${colorType}, interlace=${interlace}).`
        )
      }
      sawIhdr = true
    } else if (type === 'IDAT') {
      if (!sawIhdr) {
        throw new Error('IDAT chunk encountered before IHDR in Lulu sprite.')
      }
      idatChunks.push(data)
    } else if (type === 'IEND') {
      sawIend = true
      break
    }

    offset = crcEnd
  }

  if (!sawIhdr || !sawIend || idatChunks.length === 0) {
    throw new Error('Incomplete PNG chunks in Lulu sprite.')
  }

  const raw = inflateSync(Buffer.concat(idatChunks))
  const bytesPerPixel = 4
  const stride = width * bytesPerPixel
  const expectedRawLength = (stride + 1) * height
  if (raw.length !== expectedRawLength) {
    throw new Error(
      `Unexpected PNG scanline length (${raw.length}, expected ${expectedRawLength}).`
    )
  }

  const rgba = new Uint8Array(width * height * bytesPerPixel)
  for (let y = 0; y < height; y++) {
    const rowIn = y * (stride + 1)
    const filterType = raw[rowIn] ?? 0
    const rowOut = y * stride

    for (let i = 0; i < stride; i++) {
      const x = raw[rowIn + 1 + i] ?? 0
      const a = i >= bytesPerPixel ? (rgba[rowOut + i - bytesPerPixel] ?? 0) : 0
      const b = y > 0 ? (rgba[rowOut - stride + i] ?? 0) : 0
      const c =
        y > 0 && i >= bytesPerPixel
          ? (rgba[rowOut - stride + i - bytesPerPixel] ?? 0)
          : 0

      let value: number
      if (filterType === 0) {
        value = x
      } else if (filterType === 1) {
        value = (x + a) & 0xff
      } else if (filterType === 2) {
        value = (x + b) & 0xff
      } else if (filterType === 3) {
        value = (x + ((a + b) >> 1)) & 0xff
      } else if (filterType === 4) {
        value = (x + paethPredictor(a, b, c)) & 0xff
      } else {
        throw new Error(`Unsupported PNG filter type ${filterType}.`)
      }
      rgba[rowOut + i] = value
    }
  }

  return { width, height, rgba }
}

function trimTransparentBounds(image: SpriteImage): SpriteImage {
  let minX = image.width
  let minY = image.height
  let maxX = -1
  let maxY = -1

  for (let y = 0; y < image.height; y++) {
    for (let x = 0; x < image.width; x++) {
      const alpha = image.rgba[(y * image.width + x) * 4 + 3] ?? 0
      if (alpha > 0) {
        if (x < minX) minX = x
        if (x > maxX) maxX = x
        if (y < minY) minY = y
        if (y > maxY) maxY = y
      }
    }
  }

  if (maxX < minX || maxY < minY) {
    throw new Error('Lulu sprite PNG contains no non-transparent pixels.')
  }

  const width = maxX - minX + 1
  const height = maxY - minY + 1
  const rgba = new Uint8Array(width * height * 4)
  for (let y = 0; y < height; y++) {
    const srcStart = ((minY + y) * image.width + minX) * 4
    const dstStart = y * width * 4
    rgba.set(image.rgba.subarray(srcStart, srcStart + width * 4), dstStart)
  }
  return { width, height, rgba }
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

function renderPixelIconPng(size: number, sprite: SpriteImage): Buffer {
  const rgba = new Uint8Array(size * size * 4)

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

  const integerScale = Math.floor((tileSize * 0.85) / sprite.width)
  const targetDrawWidth =
    integerScale >= 2
      ? integerScale * sprite.width
      : Math.round(tileSize * 0.84)
  const targetDrawHeight = Math.round(
    (targetDrawWidth * sprite.height) / sprite.width
  )
  const startX = Math.floor((size - targetDrawWidth) / 2)
  const startY = Math.floor((size - targetDrawHeight) / 2)

  for (let dy = 0; dy < targetDrawHeight; dy++) {
    const sy = Math.min(
      sprite.height - 1,
      Math.floor((dy * sprite.height) / targetDrawHeight)
    )
    for (let dx = 0; dx < targetDrawWidth; dx++) {
      const sx = Math.min(
        sprite.width - 1,
        Math.floor((dx * sprite.width) / targetDrawWidth)
      )
      const srcOffset = (sy * sprite.width + sx) * 4
      const srcAlpha = sprite.rgba[srcOffset + 3] ?? 0
      if (srcAlpha === 0) {
        continue
      }

      const x = startX + dx
      const y = startY + dy
      if (x < 0 || x >= size || y < 0 || y >= size) {
        continue
      }

      const dstOffset = (y * size + x) * 4
      const dstAlpha = rgba[dstOffset + 3] ?? 0
      const sa = srcAlpha / 255
      const da = dstAlpha / 255
      const outA = sa + da * (1 - sa)
      if (outA <= 0) {
        continue
      }

      const srcR = sprite.rgba[srcOffset] ?? 0
      const srcG = sprite.rgba[srcOffset + 1] ?? 0
      const srcB = sprite.rgba[srcOffset + 2] ?? 0
      const dstR = rgba[dstOffset] ?? 0
      const dstG = rgba[dstOffset + 1] ?? 0
      const dstB = rgba[dstOffset + 2] ?? 0

      rgba[dstOffset] = Math.round((srcR * sa + dstR * da * (1 - sa)) / outA)
      rgba[dstOffset + 1] = Math.round(
        (srcG * sa + dstG * da * (1 - sa)) / outA
      )
      rgba[dstOffset + 2] = Math.round(
        (srcB * sa + dstB * da * (1 - sa)) / outA
      )
      rgba[dstOffset + 3] = Math.round(outA * 255)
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
  const decoded = decodePngRgba(readFileSync(spritePath))
  const sprite = trimTransparentBounds(decoded)

  rmSync(iconsDir, { recursive: true, force: true })
  rmSync(path.join(buildDir, 'icon.icns'), { force: true })
  rmSync(path.join(buildDir, 'icon.ico'), { force: true })
  mkdirSync(iconsDir, { recursive: true })

  const sizes = [16, 32, 48, 64, 128, 256, 512, 1024]
  const pngBySize = new Map<number, Buffer>()
  for (const size of sizes) {
    const png = renderPixelIconPng(size, sprite)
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
