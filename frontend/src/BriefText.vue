<script setup lang="ts">
import type { Bond } from './bond'
import { kindOf, type Plan } from './campaign'

// The marketer's own words. A phrase that decides who gets the message is
// filled in; a phrase that shapes the message has a dotted line under it; a
// phrase that was asked about, or after which nobody was left, is filled in
// the colour of a question; a phrase that was not used is struck through.
// While the plan is being read a phrase is marked when its row has come,
// and what has no row (a question, an unused word) when all rows have. While the pointer or the keyboard is on a
// phrase or on a row, that phrase is dark and the rest fades.
//
// The template has no space between its tags: the brief keeps its own spaces
// (pre-wrap), so a space written there would show. A phrase can be reached
// with Tab, and lights its row (decision 14).
const props = defineProps<{
  plan: Plan
  bond: Bond
  // The numbers of the rules whose rows are on the screen; null when all are.
  read: number[] | null
  // The number of the rule after which nobody was left; 0 for none.
  emptied: number
  // The brief is being read and there is no plan yet.
  waiting?: boolean
}>()

const isRead = (rules: number[]) => props.read === null || rules.some((rule) => props.read!.includes(rule))
// The kind a part is marked as now: none while its row has not come.
const shownAs = (part: Plan['parts'][number]) => {
  const kind = kindOf(part, props.plan.rules)
  if (props.read === null || kind === null) return kind
  return (kind === 'who' || kind === 'what') && isRead(part.rules) ? kind : null
}
</script>

<template>
  <p class="brief" :class="{ focus: bond.any(), waiting }" :data-waiting="waiting || undefined"><template v-for="(part, i) in plan.parts" :key="i"><mark
        v-if="kindOf(part, plan.rules)"
        :class="[
          shownAs(part),
          {
            read: shownAs(part) === 'who',
            emptied: emptied > 0 && part.rules.includes(emptied),
            over: bond.lit({ part: i }),
          },
        ]"
        tabindex="0"
        v-on="bond.on({ part: i })"
      >{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></p>
</template>
