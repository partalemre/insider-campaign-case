<script setup lang="ts">
import type { Bond } from './bond'
import { kindOf, markOf, type Plan } from './campaign'

// The marketer's own words. Every understood phrase is underlined and carries
// the numbers of its rules; the rest is plain text.
//
// The template has no space between its tags: the brief keeps its own spaces
// (pre-wrap), so a space written there would show. A phrase is an <a> without
// an address: it can be reached with Tab, and a click on it must not change
// the hash, which is the screen's address.
defineProps<{ plan: Plan; bond: Bond }>()
</script>

<template>
  <p class="brief"><template v-for="(part, i) in plan.parts" :key="i"><a
        v-if="kindOf(part, plan.rules)"
        :class="[kindOf(part, plan.rules), { lit: bond.lit({ part: i }) }]"
        tabindex="0"
        v-on="bond.on({ part: i })"
      >{{ part.text }}<sup>{{ markOf(part) }}</sup></a><template v-else>{{ part.text }}</template></template></p>
</template>
