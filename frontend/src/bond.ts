import { reactive } from 'vue'
import type { Part } from './api'
import { lights, ruleAt, type Place, type Plan } from './campaign'

// The lit state of one brief and its rows (decision 14). The pointer and the
// keyboard are kept apart: when one leaves, what the other is on stays lit.
export function useBond(plan: () => Plan | null) {
  const at = reactive<{ hover: Place | null; focus: Place | null }>({ hover: null, focus: null })
  const parts = (): Part[] => plan()?.parts ?? []
  return {
    lit: (place: Place) => lights(parts(), at.hover, place) || lights(parts(), at.focus, place),
    // Whether the pointer or the keyboard is on anything: the rest then fades.
    any: () => at.hover !== null || at.focus !== null,
    // The rule the pointer is on, or else the keyboard; 0 for none.
    rule: () => {
      const now = plan()
      return now ? ruleAt(now, at.hover) || ruleAt(now, at.focus) : 0
    },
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
