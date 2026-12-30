<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getApp } from './api'
import { campaignInHash, writerLine } from './campaign'
import CampaignScreen from './CampaignScreen.vue'
import { ASK_AGAIN_AFTER_MS, askReadiness, readinessText, type Readiness } from './readiness'
import StartScreen from './StartScreen.vue'

// Starts as "checking": the page claims nothing before the first answer.
const readiness = ref<Readiness>('checking')
// The screens appear once the server has been ready and then stay: one
// missed answer must not take the page away from a marketer who is reading.
const everReady = ref(false)
// The model that writes the texts. Null until the server has said it; the
// bar says nothing about the writer before that.
const writer = ref<string | null>(null)

// Asks, shows the answer, then asks again after a pause. The next question
// starts only after the previous answer, so requests never pile up. The
// writer is asked for on the same beat until it is known, and not waited
// for: a slow answer there must not hold back the next question here.
async function keepAsking() {
  readiness.value = await askReadiness()
  if (readiness.value === 'ready') {
    everReady.value = true
    if (writer.value === null)
      getApp().then(
        (app) => (writer.value = app.writer),
        () => {},
      )
  }
  window.setTimeout(keepAsking, ASK_AGAIN_AFTER_MS)
}
onMounted(keepAsking)

// The hash is the address of the screen, so a reload shows the same campaign
// again: empty for the start screen, #/kampanya/12 for campaign 12.
const campaign = ref(campaignInHash(location.hash))
window.addEventListener('hashchange', () => {
  campaign.value = campaignInHash(location.hash)
})
function toStart() {
  location.hash = ''
}

// In the template there is one status line at a time: alone before the server
// has ever been ready, a strip above the screens when it stops being ready.
// The key gives every campaign its own screen and its own stream, so the old
// stream is closed when the address changes.
</script>

<template>
  <p v-if="!everReady" class="server" role="status" :data-readiness="readiness">{{ readinessText[readiness] }}</p>
  <div v-else class="screen">
    <p v-if="readiness !== 'ready'" class="server" role="status" :data-readiness="readiness">
      {{ readinessText[readiness] }}
    </p>
    <header class="bar">
      <h1 class="product">Smart Campaign Composer</h1>
      <span v-if="writer !== null" class="writer">{{ writerLine(writer) }}</span>
      <button v-if="campaign !== null" type="button" class="quiet" @click="toStart">Yeni kampanya</button>
    </header>
    <CampaignScreen v-if="campaign !== null" :id="campaign" :key="campaign" />
    <StartScreen v-else />
  </div>
</template>

<style src="./style.css"></style>
