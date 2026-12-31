<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import type { Campaign } from '../api'
import { droppedLines, droppedNote } from '../approval'
import { CHANNELS, channelName, count, laneNote, sentShare } from '../campaign'
import {
  announcement,
  canStop,
  isStale,
  isStopping,
  nobodyNote,
  nobodySends,
  reasonLines,
  sendingNote,
  sendingTitle,
  speedLine,
  STALE_NOTE,
  stillWaiting,
  timeLeft,
  waitingLine,
} from '../live'
import PaceChart from './PaceChart.vue'
import ProofCard from './ProofCard.vue'
import StopSending from './StopSending.vue'

// Step 5: the sending. One lane per channel: how many messages the sending
// service has accepted, every other state that is not empty by its fixed
// name (decision 17), how fast it goes, how long it still takes, and why a
// channel waits or a message did not go. The numbers of a lane add up to its
// total. While it runs the sending can be stopped; once it is over, the
// sending service's own record is set beside these numbers.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ fresh: []; stopped: [campaign: Campaign | null] }>()

const done = computed(() => props.campaign.status === 'done')
const flow = computed(() => props.campaign.sending?.flow ?? null)
const unknown = computed(() => CHANNELS.some((channel) => (props.campaign.sending?.[channel].unknown ?? 0) > 0))

// Whether the numbers may be old. A view with a new moment of the server's
// clock comes about once a second while messages go out; this clock notices
// when none does.
const heardAt = ref(performance.now())
const now = ref(heardAt.value)
watch(
  () => flow.value?.at,
  () => (heardAt.value = now.value = performance.now()),
)
const clock = window.setInterval(() => (now.value = performance.now()), 1000)
onUnmounted(() => window.clearInterval(clock))
const stale = computed(() => isStale(props.campaign.status, heardAt.value, now.value))
const nobody = computed(() => nobodySends(props.campaign))

// Once it cannot be stopped any more (it was, or it is over) the button and
// its question are gone. If the keyboard was on them it goes to the heading,
// which says what happened.
const stopping = computed(() => isStopping(props.campaign))
const stoppable = computed(() => canStop(props.campaign))
const heading = useTemplateRef('heading')
watch(stoppable, async (now) => {
  if (now || !document.activeElement?.closest('.stop')) return
  await nextTick()
  heading.value?.focus()
})
</script>

<template>
  <!-- The pane scrolls inside the window: the keyboard has to reach it. -->
  <div class="inner" tabindex="0" role="group" aria-label="Gönderimin durumu">
    <h1 ref="heading" tabindex="-1">{{ sendingTitle(campaign) }}</h1>
    <p class="sub">{{ sendingNote(campaign) }}</p>
    <p class="hidden" aria-live="polite" data-test="announcement">{{ announcement(campaign, stale) }}</p>

    <p v-if="stale" class="notice" data-test="stale">{{ STALE_NOTE }}</p>
    <p v-else-if="nobody" class="notice" data-test="nobody-sends">{{ nobodyNote(campaign) }}</p>
    <StopSending v-if="stoppable" :campaign="campaign" @stopped="(view) => emit('stopped', view)" />

    <div v-if="campaign.sending" class="lanes" :class="{ stale }">
      <div v-for="channel in CHANNELS" :key="channel" class="lane">
        <p class="top">
          <b>{{ channelName[channel] }}</b>
          <span>
            <b :data-test="`count-sent-${channel}`">{{ count(campaign.sending[channel].sent) }}</b> /
            <span :data-test="`count-total-${channel}`">{{ count(campaign.sending[channel].total) }}</span> gönderildi
          </span>
        </p>
        <div class="track"><i :class="channel" :style="{ width: `${sentShare(campaign.sending[channel])}%` }"></i></div>
        <p class="note" :data-test="`lane-note-${channel}`">{{ laneNote(campaign.sending[channel], stopping) }}</p>
        <!-- After a stop nothing goes out any more: no speed, no time left. -->
        <template v-if="flow && !stopping && stillWaiting(campaign.sending[channel]) > 0">
          <!-- Old numbers say nothing about how long it takes, and with nobody sending no channel is being tried. -->
          <template v-if="!stale">
            <p v-if="!nobody && flow[channel].waiting !== ''" class="notice" :data-test="`waiting-${channel}`" :data-why="flow[channel].waiting">
              {{ waitingLine(campaign.sending[channel], flow[channel], flow.at) }}
            </p>
          </template>
          <!-- One line for both: the two charts stand on the first screen of a laptop. -->
          <div class="pace">
            <p v-if="!stale" class="left" :data-test="`time-left-${channel}`">{{ timeLeft(campaign.sending[channel], flow[channel], flow.at, nobody) }}</p>
            <p class="speed" :data-test="`speed-${channel}`">{{ speedLine(flow[channel], flow.limit) }}</p>
          </div>
        </template>
        <PaceChart v-if="flow && campaign.sending[channel].total > 0" :channel="channel" :lane="flow[channel]" :limit="flow.limit" />
        <ul v-if="reasonLines(channel, campaign.sending.reasons, stopping).length > 0" class="reasons" :data-test="`reasons-${channel}`">
          <li v-for="line in reasonLines(channel, campaign.sending.reasons, stopping)" :key="line">{{ line }}</li>
        </ul>
      </div>
    </div>
    <ProofCard v-if="done" :id="campaign.id" />
    <!-- The people of the approved list who got no message after all, and why. -->
    <div v-if="campaign.list && campaign.list.dropped.length > 0" class="quiet-note" data-test="dropped">
      <p>{{ droppedNote(campaign) }}</p>
      <ul>
        <li v-for="line in droppedLines(campaign.list.dropped)" :key="line">{{ line }}</li>
      </ul>
    </div>
    <p v-if="unknown" class="quiet-note">
      Sonucu bilinmeyen mesaj yeniden gönderilmez: aynı kişiye iki kez gitmesin.
    </p>
  </div>

  <div class="actions">
    <p></p>
    <a class="second" href="/ledger" target="_blank" rel="noopener">Gönderim servisinin kayıt defteri</a>
    <button type="button" class="main" @click="emit('fresh')">Yeni kampanya</button>
  </div>
</template>

<style scoped>
.notice{margin-top:14px;border-radius:10px;padding:12px 16px;background:var(--ground);font-size:15px;font-weight:600}
.pace{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:baseline;gap:0 16px;margin-top:5px}
.left{font-weight:600}
.speed{font-size:15px;color:var(--soft)}
.reasons{margin-top:10px;display:grid;gap:4px;font-size:15px;color:var(--soft)}
/* Old numbers are faint and still easy to read. */
.stale,.stale .top{color:var(--soft)}
.stale .track,.stale figure :deep(svg){opacity:.45}
</style>
