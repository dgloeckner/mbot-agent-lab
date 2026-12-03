import type { RefObject } from 'preact'
import { useLayoutEffect } from 'preact/hooks'

/**
 * Closes an open menu or popover on Escape and on a press outside of it.
 * A layout effect: the keys work from the moment the menu is on screen.
 */
export function useDismiss(open: boolean, ref: RefObject<HTMLElement | null>, close: () => void) {
  useLayoutEffect(() => {
    if (!open) return
    const onEvent = (ev: Event) => {
      if (ev instanceof KeyboardEvent ? ev.key === 'Escape' : !ref.current?.contains(ev.target as Node)) close()
    }
    document.addEventListener('pointerdown', onEvent)
    document.addEventListener('keydown', onEvent)
    return () => {
      document.removeEventListener('pointerdown', onEvent)
      document.removeEventListener('keydown', onEvent)
    }
  }, [open])
}
