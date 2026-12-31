import { unzipSync } from 'fflate'

export type Section = { title: string; rows: string[][]; prose?: boolean; limited?: boolean }
const maxRows = 1000,
  maxCols = 64
const decoder = new TextDecoder()

// Only read the XML parts we display. No OOXML macros, external relationships,
// embedded objects, formula evaluation or network resources.
export function office(bytes: Uint8Array, ext: string): Section[] {
  let total = 0,
    count = 0
  const parts = unzipSync(bytes, {
    filter(entry) {
      if (++count > 5000) throw Error()
      if (
        !/^(word\/document|xl\/(workbook|sharedStrings|worksheets\/sheet\d+)|ppt\/slides\/slide\d+)\.xml$/.test(
          entry.name,
        ) &&
        entry.name !== 'xl/_rels/workbook.xml.rels'
      )
        return false
      total += entry.originalSize
      if (total > 16 << 20 || entry.originalSize > 8 << 20) throw Error()
      return true
    },
  })
  function xml(path: string) {
    if (!parts[path]) throw Error()
    const raw = decoder.decode(parts[path])
    if (/<!DOCTYPE|<!ENTITY/i.test(raw)) throw Error()
    const doc = new DOMParser().parseFromString(raw, 'application/xml')
    if (doc.querySelector('parsererror')) throw Error()
    return doc
  }
  const all = (el: Element | Document, tag: string) =>
    Array.from(el.getElementsByTagNameNS('*', tag))
  const text = (el: Element) =>
    all(el, 't')
      .map((t) => t.textContent)
      .join('')
  const paths = Object.keys(parts).sort((a, b) => a.localeCompare(b, 'en', { numeric: true }))
  if (ext === 'xlsx') {
    const strings = parts['xl/sharedStrings.xml']
      ? all(xml('xl/sharedStrings.xml'), 'si').map(text)
      : []
    const names = new Map<string, string>()
    if (parts['xl/workbook.xml'] && parts['xl/_rels/workbook.xml.rels']) {
      const rels = all(xml('xl/_rels/workbook.xml.rels'), 'Relationship')
      for (const sheet of all(xml('xl/workbook.xml'), 'sheet')) {
        const rel = rels.find((r) => r.getAttribute('Id') === sheet.getAttribute('r:id'))
        const target = rel?.getAttribute('Target')?.split('/').pop()
        if (target) names.set(target, sheet.getAttribute('name') || target)
      }
    }
    let cells = 0,
      chars = 0
    return paths
      .filter((p) => p.startsWith('xl/worksheets/'))
      .map((path, i) => {
        const rows = all(xml(path), 'row')
        let limited = rows.length > maxRows
        const body = rows.slice(0, maxRows).map((row) => {
          const line: string[] = []
          for (const cell of all(row, 'c')) {
            const col = cell.getAttribute('r')?.match(/^[A-Z]+/)?.[0]
            const index = col
              ? [...col].reduce((v, c) => v * 26 + c.charCodeAt(0) - 64, 0) - 1
              : line.length
            if (index >= maxCols) {
              limited = true
              continue
            }
            const kind = cell.getAttribute('t')
            const raw = all(cell, 'v')[0]?.textContent ?? ''
            const val =
              kind === 's'
                ? (strings[Number(raw)] ?? '')
                : kind === 'inlineStr'
                  ? text(cell)
                  : kind === 'b'
                    ? raw === '1'
                      ? 'TRUE'
                      : 'FALSE'
                    : raw
            if (++cells > 100000 || (chars += val.length) > 4000000) throw Error()
            while (line.length < index) line.push('')
            line[index] = val
          }
          return line
        })
        return {
          title: names.get(path.split('/').pop()!) || '工作表 ' + (i + 1),
          rows: body,
          limited,
        }
      })
  }
  const docs =
    ext === 'docx' ? ['word/document.xml'] : paths.filter((p) => p.startsWith('ppt/slides/'))
  return docs.map((path, i) => {
    const lines = all(xml(path), 'p').map(text).filter(Boolean)
    return {
      title: ext === 'docx' ? '文档正文' : '第 ' + (i + 1) + ' 张',
      prose: true,
      rows: lines.slice(0, 3000).map((s) => [s]),
      limited: lines.length > 3000,
    }
  })
}

export function delimited(raw: string, sep = ','): Section {
  if (raw.length > 4_000_000) throw Error()
  const rows: string[][] = []
  let row: string[] = [],
    value = '',
    quoted = false,
    limited = false
  const endCell = () => {
    if (row.length < maxCols) row.push(value)
    else limited = true
    value = ''
  }
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i]
    if (c === '"' && (quoted || !value)) {
      if (quoted && raw[i + 1] === '"') {
        value += '"'
        i++
      } else quoted = !quoted
    } else if (!quoted && c === sep) endCell()
    else if (!quoted && (c === '\n' || c === '\r')) {
      if (c === '\r' && raw[i + 1] === '\n') i++
      endCell()
      rows.push(row)
      row = []
      if (rows.length >= maxRows) {
        limited ||= i + 1 < raw.length
        break
      }
    } else value += c
  }
  if (row.length || value) {
    endCell()
    rows.push(row)
  }
  return { title: '数据表', rows, limited }
}
