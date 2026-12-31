// @ts-expect-error The JS wrapper omits the high-level decoder declarations.
import heif from 'libheif-js'

self.onmessage = ({ data }) => {
  try {
    const image = new heif.HeifDecoder().decode(data)[0]
    const width = image.get_width(),
      height = image.get_height()
    if (!width || !height || width * height > 24_000_000 || Math.max(width, height) > 16384)
      throw Error()
    image.display(new ImageData(width, height), (pixels: ImageData | null) => {
      if (pixels) self.postMessage(pixels, { transfer: [pixels.data.buffer] })
      else self.postMessage(null)
    })
  } catch {
    self.postMessage(null)
  }
}
