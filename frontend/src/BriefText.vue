<script setup lang="ts">
import type { Bond } from './bond'
import { kindOf, type Plan } from './campaign'

// The marketer's own words. A phrase that decides who gets the message is
// filled in once its rule has been read; a phrase that shapes the message
// has a dotted line under it; a phrase that was asked about, or after which
// nobody was left, is filled in the colour of a question; a phrase that was
// not used is struck through. While the pointer or the keyboard is on a
// phrase or on a row, that phrase is dark and the rest fades.
//
// The template has no space between its tags: the brief keeps its own spaces
// (pre-wrap), so a space written there would show. A phrase can be reached
// with Tab, and lights its row (decision 14).
const props = defineProps<{
  plan: Plan
  bond: Bond
  // The numbers of the audience rules read so far; null when all are.
  read: number[] | null
  // The number of the rule after which nobody was left; 0 for none.
  emptied: number
}>()

const isRead = (rules: number[]) => props.read === null || rules.some((rule) => props.read!.includes(rule))
</script>

<template>
  <p class="brief" :class="{ focus: bond.any() }"><template v-for="(part, i) in plan.parts" :key="i"><mark
        v-if="kindOf(part, plan.rules)"
        :class="[
          kindOf(part, plan.rules),
          {
            read: kindOf(part, plan.rules) === 'who' && isRead(part.rules),
            emptied: emptied > 0 && part.rules.includes(emptied),
            over: bond.lit({ part: i }),
          },
        ]"
        tabindex="0"
        v-on="bond.on({ part: i })"
      >{{ part.text }}</mark><template v-else>{{ part.text }}</template></template></p>
</template>
