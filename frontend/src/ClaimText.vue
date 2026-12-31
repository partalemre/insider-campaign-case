<script setup lang="ts">
import { computed } from 'vue'
import type { Claim } from './api'
import { piecesOf } from './sources'

// A text as it is read, sentence by sentence: one that a correction changed
// is marked for a moment, and the words that rest on the marketer's own have
// a thin line under them. Such words can be reached with Tab; `lit` is the
// one the pointer or the keyboard is on.
//
// The template has no space between its tags: the text keeps its own.
const props = defineProps<{
  text: string
  swapped: boolean[]
  claims: Claim[]
  where: Claim['in']
  lit: Claim | null
  // What the ids of the descriptions begin with; one stands for each claim.
  says: string
}>()
defineEmits<{ over: [claim: Claim | null]; on: [claim: Claim | null] }>()
const sentences = computed(() => piecesOf(props.text, props.claims, props.where))
</script>

<template>
  <span v-for="(pieces, n) in sentences" :key="n" :class="{ swapped: swapped[n] }"><template v-for="(piece, i) in pieces" :key="i"><mark
        v-if="piece.claim >= 0"
        class="claim"
        :class="{ lit: lit === claims[piece.claim] }"
        tabindex="0"
        :aria-describedby="`${says}-${piece.claim}`"
        @mouseenter="$emit('over', claims[piece.claim]!)"
        @mouseleave="$emit('over', null)"
        @focus="$emit('on', claims[piece.claim]!)"
        @blur="$emit('on', null)"
      >{{ piece.text }}</mark><template v-else>{{ piece.text }}</template></template></span>
</template>

<style scoped>
.claim{background:none;color:inherit;border-radius:3px;text-decoration:underline;text-decoration-thickness:1px;text-underline-offset:4px;text-decoration-color:var(--ink)}
.claim.lit{background:var(--pine);color:#fff;text-decoration-color:transparent}
</style>
