// Check encoded dimensions before any browser decoder allocates a full frame.
// Read only the header. Very large JPEG metadata is rejected conservatively.
const pixels = 12_000_000
const side = 16384
export async function screenshotSize(file: File) {
  if (!file.size || file.size > 12 * 1024 * 1024) throw Error()
  const data = new DataView(await file.slice(0, 512 * 1024).arrayBuffer())
  const u8 = (i: number) => data.getUint8(i)
  const u16 = (i: number) => data.getUint16(i, true)
  const u24 = (i: number) => u16(i) + 65536 * u8(i + 2)
  const word = (i: number) => data.getUint32(i)
  let width = 0, height = 0, rotated = false
  if (file.type === 'image/png' && word(0) === 0x89504e47 && word(4) === 0x0d0a1a0a &&
      word(8) === 13 && word(12) === 0x49484452) {
    width = word(16)
    height = word(20)
  } else if (file.type === 'image/jpeg' && data.getUint16(0) === 0xffd8) {
    let at = 2
    while (at < data.byteLength && u8(at) === 0xff) {
      while (u8(at) === 0xff) at++
      const marker = u8(at++)
      const length = data.getUint16(at)
      if (length < 2 || marker === 0xda || marker === 0xd9) break
      if (marker === 0xe1 && length >= 16 && word(at + 2) === 0x45786966) {
        // EXIF orientation 5–8 swaps the display axes before bitmap resizing.
        const tiff = at + 8, little = u16(tiff) === 0x4949
        const read = (i: number) => data.getUint16(i, little)
        const directory = tiff + data.getUint32(tiff + 4, little)
        if (directory + 2 <= at + length) {
          const count = read(directory)
          for (let n = 0; n < count; n++) {
            const entry = directory + 2 + n * 12
            if (entry + 12 > at + length) break
            if (read(entry) === 0x112) rotated = read(entry + 8) >= 5 && read(entry + 8) <= 8
          }
        }
      }
      if (marker === 0xc0 || marker === 0xc1 || marker === 0xc2) {
        height = data.getUint16(at + 3)
        width = data.getUint16(at + 5)
        break
      }
      at += length
    }
  } else if (file.type === 'image/webp' && word(0) === 0x52494646 && word(8) === 0x57454250) {
    switch (word(12)) {
      case 0x56503858: // VP8X, static canvas only
        if (u8(20) & 2) throw Error()
        width = u24(24) + 1
        height = u24(27) + 1
        break
      case 0x56503820: // VP8
        width = u16(26) & 0x3fff
        height = u16(28) & 0x3fff
        break
      case 0x5650384c: // VP8L
        width = (u16(21) & 0x3fff) + 1
        height = ((u24(22) >> 6) & 0x3fff) + 1
    }
  }
  if (!width || !height || width * height > pixels || Math.max(width, height) > side) throw Error()
  if (rotated) [width, height] = [height, width]
  const factor = Math.min(1, 1440 / Math.max(width, height))
  return { width: Math.max(1, Math.round(width * factor)), height: Math.max(1, Math.round(height * factor)) }
}
