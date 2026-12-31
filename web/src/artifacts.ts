export const media: Record<string, string> = {
  mp3: 'audio/mpeg',
  m4a: 'audio/mp4',
  aac: 'audio/aac',
  wav: 'audio/wav',
  ogg: 'audio/ogg',
  flac: 'audio/flac',
  opus: 'audio/ogg',
  mp4: 'video/mp4',
  webm: 'video/webm',
  mov: 'video/quicktime',
  m4v: 'video/mp4',
  svg: 'image/svg+xml',
  avif: 'image/avif',
  jpg: 'image/jpeg',
  jpeg: 'image/jpeg',
  png: 'image/png',
  webp: 'image/webp',
  gif: 'image/gif',
}
const extra = new Set([
  'heic',
  'heif',
  'pdf',
  'docx',
  'xlsx',
  'pptx',
  'csv',
  'tsv',
  'html',
  'htm',
  'json',
  'txt',
  'md',
])
export function previewType(path: string) {
  const ext = path.split('.').pop()?.toLowerCase() ?? ''
  return Object.hasOwn(media, ext) || extra.has(ext) ? ext : ''
}
