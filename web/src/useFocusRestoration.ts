import { nextTick, type Ref } from 'vue'

export interface FocusRestorationOptions {
  fallback?: () => HTMLElement | null | undefined
}

const FOCUSABLE_SELECTOR = [
  '[data-focus-initial]',
  'header button:not([disabled])',
  'button:not([disabled])',
  'a[href]',
  'input:not([disabled]):not([hidden])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  'summary',
  '[tabindex]:not([tabindex="-1"])',
].join(', ')

function isFocusable(el: HTMLElement | null | undefined): el is HTMLElement {
  if (!el || !el.isConnected) return false
  if (el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true') return false
  return el.getClientRects().length > 0
}

export function useFocusRestoration(options: FocusRestorationOptions = {}) {
  let saved: HTMLElement | null = null

  function capture(trigger?: HTMLElement | null) {
    const candidate =
      trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : null)
    if (candidate && candidate !== document.body && candidate !== document.documentElement) {
      saved = candidate
    }
  }

  async function focusInto(
    target:
      | HTMLElement
      | Ref<HTMLElement | undefined>
      | (() => HTMLElement | null | undefined),
  ) {
    await nextTick()
    const root =
      typeof target === 'function'
        ? target()
        : target && 'value' in target
          ? target.value
          : target
    if (!root) return
    const focusTarget =
      root.querySelector<HTMLElement>(FOCUSABLE_SELECTOR) ??
      (root.hasAttribute('tabindex') ? root : null)
    focusTarget?.focus()
  }

  async function restore() {
    await nextTick()
    const target = isFocusable(saved) ? saved : options.fallback?.()
    saved = null
    if (isFocusable(target)) {
      target.focus()
    }
  }

  function clear() {
    saved = null
  }

  return { capture, focusInto, restore, clear }
}
