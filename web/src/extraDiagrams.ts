// Small static renderers for the common data-only forms missing from
// beautiful-mermaid. Reject unsupported syntax so the source remains visible.
type Theme = {
  bg: string
  fg: string
  surface: string
  border: string
  accent: string
  muted: string
}
const esc = (s: string) =>
  s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;')
const width = (s: string) => Array.from(s).reduce((n, c) => n + (c.charCodeAt(0) > 127 ? 16 : 9), 0)
const day = 86400000
export function extraDiagram(raw: string, c: Theme) {
  const [header, ...lines] = raw.split(/\r?\n/).filter((l) => l.trim())
  const kind = header.split(/\s/)[0].toLowerCase()
  if (!['pie', 'timeline', 'mindmap', 'gantt'].includes(kind)) return
  const palette = [c.accent, '#119c85', '#e39a3d', '#ba5486', '#559aca', '#9274c9']
  let title = '',
    w = 400,
    h = 50,
    html = ''
  const text = (x: number, y: number, s: string, color = c.fg) =>
    `<text x="${x}" y="${y}" fill="${color}">${esc(s)}</text>`
  const box = (x: number, y: number, b: number, d: number, color: string) =>
    `<rect x="${x}" y="${y}" width="${b}" height="${d}" rx="5" fill="${color}"/>`
  const line = (x: number, y: number, u: number, v: number) =>
    `<path d="M${x} ${y} L${u} ${v}" stroke="${c.border}" stroke-width="2"/>`
  if (kind === 'mindmap') {
    const parents: { indent: number; x: number; y: number }[] = []
    for (const row of lines) {
      const indent = row.search(/\S/)
      while (parents.length && parents.at(-1)!.indent >= indent) parents.pop()
      if (!parents.length && html) throw Error()
      const label = row.trim().replace(/^[\w-]*[({\[]+(.+?)[)}\]]+$/, '$1')
      const x = 18 + parents.length * 40,
        y = h - 18
      const parent = parents.at(-1)
      if (parent) html += line(parent.x, parent.y + 16, parent.x, y) + line(parent.x, y, x, y)
      html +=
        box(x, y - 16, width(label) + 30, 32, parent ? c.surface : c.accent) +
        text(x + 13, y + 5, label, parent ? c.fg : c.bg)
      parents.push({ indent, x: x + 18, y })
      h += 46
      w = Math.max(w, x + width(label) + 52)
    }
  } else if (kind === 'pie') {
    title = header.replace(/^pie\s*(?:showData\s*)?(?:title\s*)?/i, '')
    const data: { name: string; n: number }[] = []
    for (const row of lines) {
      if (/^title\s/i.test(row.trim())) {
        title = row.trim().slice(6)
        continue
      }
      const m = row.match(/^\s*"(.+)"\s*:\s*([\d.]+)\s*$/)
      if (!m || !Number.isFinite(+m[2])) throw Error()
      data.push({ name: m[1], n: +m[2] })
    }
    const total = data.reduce((a, b) => a + b.n, 0)
    if (!total || !Number.isFinite(total)) throw Error()
    h = Math.max(274, 72 + data.length * 29)
    const y = h / 2 + 16
    let a = -Math.PI / 2
    for (const [i, d] of data.entries()) {
      const b = a + (Math.PI * 2 * d.n) / total,
        color = palette[i % palette.length]
      const point = (v: number) => `${120 + 98 * Math.cos(v)} ${y + 98 * Math.sin(v)}`
      if (d.n === total) html += `<circle cx="120" cy="${y}" r="98" fill="${color}"/>`
      else if (d.n)
        html += `<path d="M120 ${y} L${point(a)} A98 98 0 ${b - a > Math.PI ? 1 : 0} 1 ${point(b)}Z" fill="${color}"/>`
      const label = d.name + '   ' + d.n + '  (' + Math.round((1000 * d.n) / total) / 10 + '%)'
      html += box(244, 58 + i * 29, 13, 13, color) + text(266, 70 + i * 29, label)
      w = Math.max(w, width(label) + 290)
      a = b
    }
  } else {
    const dates = new Map<string, number>()
    const rows: { name: string; start: number; end: number; color: string; y: number }[] = []
    let prev = NaN
    for (const row of lines.map((l) => l.trim())) {
      if (/^title\s/i.test(row)) {
        title = row.slice(6)
        continue
      }
      if (/^section\s/i.test(row)) {
        html += text(18, h + 18, row.slice(8), c.accent)
        w = Math.max(w, width(row) + 38)
        h += 36
        continue
      }
      if (kind === 'timeline') {
        const [period, ...entries] = row.split(/\s*:\s*/)
        if (!entries.length) throw Error()
        const left = Math.max(118, width(period) + 46)
        html +=
          line(22, h, 22, h + entries.length * 28 + 12) +
          box(16, h + 9, 12, 12, c.accent) +
          text(40, h + 20, period, c.accent)
        for (const entry of entries) {
          html += text(left, h + 20, entry)
          w = Math.max(w, left + width(entry) + 24)
          h += 28
        }
        h += 12
        continue
      }
      if (/^dateFormat\s+YYYY-MM-DD$/i.test(row) || /^axisFormat\s+/i.test(row)) continue
      const m = row.match(/^([^:]+):(.+)$/)
      if (!m) throw Error()
      const fields = m[2].split(',').map((v) => v.trim())
      let color = c.accent
      while (/^(done|active|crit|milestone)$/.test(fields[0])) {
        const tag = fields.shift()
        if (tag === 'done') color = palette[1]
        if (tag === 'crit') color = palette[3]
      }
      const end = fields.pop() || ''
      const id =
        fields.length === 2 ||
        (fields.length === 1 && /^[\w-]+$/.test(fields[0]) && !/^\d{4}-/.test(fields[0]))
          ? fields.shift()
          : ''
      if (fields.length > 1) throw Error()
      const start = fields[0]
      const from = !start
        ? prev
        : start.startsWith('after ')
          ? Math.max(
              ...start
                .slice(6)
                .split(/\s+/)
                .map((n) => dates.get(n) ?? NaN),
            )
          : Date.parse(start)
      const duration = /^(\d+)(d|w|h)$/.exec(end)
      prev = duration
        ? from + +duration[1] * day * (duration[2] === 'w' ? 7 : duration[2] === 'h' ? 1 / 24 : 1)
        : Date.parse(end)
      if (!Number.isFinite(from + prev) || prev < from) throw Error()
      if (id) dates.set(id, prev)
      rows.push({ name: m[1].trim(), start: from, end: prev, color, y: h })
      h += 36
    }
    if (kind === 'gantt') {
      if (!rows.length) throw Error()
      const lo = Math.min(...rows.map((r) => r.start)),
        hi = Math.max(...rows.map((r) => r.end))
      const x = Math.max(...rows.map((r) => width(r.name))) + 42,
        scale = 380 / (hi - lo || day)
      w = Math.max(w, x + 405)
      for (const r of rows)
        html +=
          text(18, r.y + 21, r.name) +
          box(
            x + (r.start - lo) * scale,
            r.y + 5,
            Math.max(4, (r.end - r.start) * scale),
            22,
            r.color,
          )
      const date = (v: number) => new Date(v).toISOString().slice(0, 10)
      html +=
        line(x, h, x + 380, h) +
        text(x, h + 22, date(lo), c.muted) +
        text(x + 292, h + 22, date(hi), c.muted)
      h += 42
    }
  }
  w = Math.max(w, width(title) + 46)
  if (!html || w > 4096 || h > 10000) throw Error()
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" font-family="system-ui" font-size="15">${box(0, 0, w, h, c.bg)}${title ? text(18, 30, title) : ''}${html}</svg>`
}
