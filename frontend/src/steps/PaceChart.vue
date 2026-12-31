<script setup lang="ts">
import { computed } from 'vue'
import type { Channel, Lane } from '../api'
import { chartOf, chartText } from '../live'

// The messages of one channel in each of the last 30 seconds, under the line
// of the limit. Light bars on the dark ground of the dots, where the colour
// of both channels is easy to see. The same is said in words.
const props = defineProps<{ channel: Channel; lane: Lane; limit: number }>()
const HEIGHT = 56
const chart = computed(() => chartOf(props.lane, props.limit, HEIGHT))
</script>

<template>
  <figure>
    <svg
      :viewBox="`0 0 ${lane.recent.length} ${HEIGHT}`"
      preserveAspectRatio="none"
      role="img"
      :aria-label="chartText(channel, lane, limit)"
      :data-test="`pace-${channel}`"
    >
      <rect v-for="bar in chart.bars" :key="bar.x" :class="channel" :x="bar.x + 0.12" :y="bar.y" width="0.76" :height="bar.height" />
      <line x1="0" :x2="lane.recent.length" :y1="chart.limit" :y2="chart.limit" />
    </svg>
    <figcaption aria-hidden="true"><span>30 saniye önce</span><span>kesik çizgi: sınır, saniyede {{ limit }}</span><span>şimdi</span></figcaption>
  </figure>
</template>

<style scoped>
figure{margin:10px 0 0}
svg{display:block;width:100%;height:64px;border-radius:8px;background:var(--pine)}
.sms{fill:var(--sms)}
.email{fill:var(--email)}
line{stroke:#fff;stroke-width:1.5;stroke-dasharray:6 4;vector-effect:non-scaling-stroke}
figcaption{display:flex;flex-wrap:wrap;justify-content:space-between;gap:0 12px;margin-top:3px;font-size:13px;color:var(--soft)}
</style>
