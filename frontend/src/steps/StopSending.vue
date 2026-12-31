<script setup lang="ts">
import { nextTick, ref, useTemplateRef } from 'vue'
import { stopCampaign, type Campaign } from '../api'
import { STOP_QUESTION, stopLines } from '../live'

// Stops the sending, for good. The first press only says what will happen
// and asks; the second one stops. It is not the main button of the step.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ stopped: [campaign: Campaign | null] }>()

const asking = ref(false)
const busy = ref(false)
const refusal = ref('')
const question = useTemplateRef('question')
const opener = useTemplateRef('opener')

// The focus goes to the question, so that it is read before anything is
// pressed, and back to the button when nothing was stopped.
async function ask() {
  asking.value = true
  refusal.value = ''
  await nextTick()
  question.value?.focus()
}
async function leave() {
  if (busy.value) return
  asking.value = false
  await nextTick()
  opener.value?.focus()
}
// The buttons are not disabled while the server is asked: that would take the
// keyboard off them. A second press does nothing. An answer without a view
// means that it was stopped; the live view brings the rest.
async function stop() {
  if (busy.value) return
  busy.value = true
  refusal.value = ''
  try {
    emit('stopped', await stopCampaign(props.campaign.id))
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  busy.value = false
}
</script>

<template>
  <div class="stop">
    <button v-if="!asking" ref="opener" type="button" class="open" @click="ask">Gönderimi durdur</button>
    <div v-else class="ask" role="group" aria-labelledby="stop-question" data-test="stop-question" @keydown.esc="leave">
      <h2 id="stop-question" ref="question" tabindex="-1" aria-describedby="stop-lines">{{ STOP_QUESTION }}</h2>
      <ul id="stop-lines">
        <li v-for="line in stopLines(campaign)" :key="line">{{ line }}</li>
      </ul>
      <p v-if="refusal" class="problem" role="alert">{{ refusal }}</p>
      <p class="answers">
        <button type="button" class="yes" :aria-disabled="busy" @click="stop">{{ busy ? 'Durduruluyor…' : 'Evet, durdur' }}</button>
        <button type="button" :aria-disabled="busy" @click="leave">Vazgeç</button>
      </p>
    </div>
  </div>
</template>

<style scoped>
.stop{margin-top:18px}
.ask{border-radius:14px;background:var(--ask-ground);padding:18px 20px}
h2{margin:0;font-size:18px}
h2:focus{outline:0}
ul{margin-top:8px;display:grid;gap:5px;font-size:15px}
button{background:#fff;border:1.5px solid var(--line);border-radius:9px;padding:8px 14px;font-size:15px;font-weight:600;color:var(--ink)}
.open{border-color:var(--ink)}
button:hover{border-color:var(--ask)}
.yes{background:var(--ask);border-color:var(--ask);color:#fff}
</style>
