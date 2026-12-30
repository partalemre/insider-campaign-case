import { reactive } from 'vue'
import type { Part } from './api'
import { lights, type Place } from './campaign'

// The lit state of one brief and its rows (decision 14). The pointer and the
// keyboard are kept apart: when one leaves, what the other is on stays lit.
export function useBond(parts: () => Part[]) {
  const at = reactive<{ hover: Place | null; focus: Place | null }>({ hover: null, focus: null })
  return {
    lit: (place: Place) => lights(parts(), at.hover, place) || lights(parts(), at.focus, place),
    // The listeners of a part or a row, for v-on.
    on: (place: Place) => ({
      mouseenter: () => void (at.hover = place),
      mouseleave: () => void (at.hover = null),
      focus: () => void (at.focus = place),
      blur: () => void (at.focus = null),
    }),
  }
}

export type Bond = ReturnType<typeof useBond>
