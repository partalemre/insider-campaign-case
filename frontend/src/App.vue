<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getApp } from './api'
import Composer from './Composer.vue'
import { ASK_AGAIN_AFTER_MS, askReadiness, readinessText, type Readiness } from './readiness'
import { fieldsOfThePage, mustReload, ownBuild } from './version'

// Starts as "checking": the page claims nothing before the first answer.
const readiness = ref<Readiness>('checking')
// The screens appear once the server has been ready and then stay: one
// missed answer must not take the page away from a marketer who is reading.
const everReady = ref(false)
// The model that writes the texts. Null until the server has said it; the
// bar says nothing about the writer before that.
const writer = ref<string | null>(null)
// The build of the page the server has, as its last answer said.
let served: string | null = null

// Asks, shows the answer, then asks again after a pause. The next question
// starts only after the previous answer, so requests never pile up. The
// writer is asked for on the same beat until it is known, and not waited
// for: a slow answer there must not hold back the next question here.
async function keepAsking() {
  readiness.value = await askReadiness(fetch, (build) => (served = build))
  if (readiness.value === 'ready') {
    // Only now, not while the new server is still preparing: until then the
    // marketer keeps the screen they are reading.
    if (mustReload(ownBuild(), served, fieldsOfThePage())) return location.reload()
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

// In the template there is one status line at a time: alone before the server
// has ever been ready, a strip above the screen when it stops being ready.
</script>

<template>
  <p v-if="!everReady" class="server" role="status" :data-readiness="readiness">{{ readinessText[readiness] }}</p>
  <div v-else class="screen">
    <p v-if="readiness !== 'ready'" class="server" role="status" :data-readiness="readiness">
      {{ readinessText[readiness] }}
    </p>
    <Composer :writer="writer" />
  </div>
</template>

<style src="./style.css"></style>
