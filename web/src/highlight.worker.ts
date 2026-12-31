import hljs from 'highlight.js/lib/common'
import vue from 'highlight.js/lib/languages/xml'
import rust from 'highlight.js/lib/languages/rust'
import kotlin from 'highlight.js/lib/languages/kotlin'
import dart from 'highlight.js/lib/languages/dart'
hljs.registerLanguage('vue', vue)
hljs.registerLanguage('rust', rust)
hljs.registerLanguage('kotlin', kotlin)
hljs.registerLanguage('dart', dart)
self.onmessage = ({ data: { text, language } }) => {
  try {
    const name = language === 'sh' || language === 'shell' ? 'bash' : language
    self.postMessage(
      hljs.getLanguage(name)
        ? hljs.highlight(text, { language: name, ignoreIllegals: true }).value
        : '',
    )
  } catch {
    self.postMessage('')
  }
}
