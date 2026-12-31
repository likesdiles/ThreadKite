import { extraDiagram } from './extraDiagrams'
import { renderMermaidSVG } from 'beautiful-mermaid'

// ELK checks for a document to choose its in-process layout engine. Otherwise
// its bundled worker tries to take over this worker's message handler.
Object.defineProperty(globalThis, 'document', { value: null })
// The layout adapter also restores self by assignment. Shadow the worker's
// getter-only property here, without touching the page or other workers.
Object.defineProperty(globalThis, 'self', { value: globalThis, writable: true })

globalThis.onmessage = ({ data: { text, dark } }) => {
  try {
    const colors = dark
      ? {
          bg: '#19191b',
          fg: '#f0f2fa',
          surface: '#282a3c',
          border: '#666da5',
          line: '#a4aac2',
          accent: '#b0b6ff',
          muted: '#c5c9de',
        }
      : {
          bg: '#ffffff',
          fg: '#1e2240',
          surface: '#f3f5ff',
          border: '#929ad7',
          line: '#747d9b',
          accent: '#424bca',
          muted: '#465071',
        }
    // Render to a static image. Never import fonts, execute click handlers or
    // insert SVG markup into the conversation's document.
    const svg = (
      extraDiagram(text, colors) ??
      renderMermaidSVG(text, {
        ...colors,
        font: 'system-ui',
        padding: 18,
        nodeSpacing: 26,
        layerSpacing: 36,
        interactive: false,
      })
    )
      .replace(/@import url\([^\n]*\);/g, '')
      // The start polygon in 1.1.3 already points backwards. Rotating it
      // again hides the arrow under its source node on bidirectional edges.
      .replace(/(<marker id="arrowhead-start[^"]*"[^>]*orient=")auto-start-reverse"/g, '$1auto"')
    if (
      svg.length > 1_500_000 ||
      !svg.includes('<text') ||
      /<(?:foreignObject|image|script|a|use|animate|set)\b|\b(?:href|on\w+)\s*=|@import|url\((?!#)/i.test(
        svg,
      )
    )
      throw Error()
    globalThis.postMessage(svg)
  } catch {
    globalThis.postMessage('')
  }
}
