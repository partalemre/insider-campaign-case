<script setup lang="ts">
import type { Bond } from './bond'
import type { Row } from './campaign'

// One row per rule: its number, the words of the brief it came from and how
// the system read them. A row and its words light up together.
defineProps<{ rows: Row[]; bond: Bond }>()
</script>

<template>
  <ul class="rows">
    <li
      v-for="(row, i) in rows"
      :key="i"
      class="row"
      :class="[row.kind, { lit: bond.lit(row.place) }]"
      tabindex="0"
      v-on="bond.on(row.place)"
    >
      <span class="num">{{ row.num }}</span>
      <span><q>{{ row.words }}</q></span>
      <span class="reading" :class="{ waits: row.kind === 'ask' }">{{ row.reading }}</span>
    </li>
  </ul>
</template>
