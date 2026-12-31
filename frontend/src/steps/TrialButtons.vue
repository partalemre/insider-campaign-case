<script setup lang="ts">
import { computed, ref } from 'vue'
import { markBought, withdrawConsent, type Campaign, type Verdict } from '../api'
import { TRIAL_NOTE, trialLabel, trialLines, UNREAD, type Trial } from '../trial'

// Two trials with the chosen person, under the strip that says who they are.
// They change the record of a made-up customer; what that means for this
// campaign is read from the server again before a word is said about it, and
// the words follow the verdict from then on.
const props = defineProps<{
  campaign: Campaign
  person: number
  verdict: Verdict
  // Reads the verdicts again; whether they are now as new as the question.
  refresh: () => Promise<boolean>
}>()

const tried = ref<Trial | null>(null)
const busy = ref(false)
const problem = ref('')
const lines = computed(() => (tried.value ? trialLines(tried.value, props.campaign, props.verdict) : []))

async function press(trial: Trial) {
  if (busy.value) return
  busy.value = true
  tried.value = null
  problem.value = ''
  try {
    if (trial === 'bought') await markBought(props.campaign.id, props.person)
    else for (const channel of ['sms', 'email'] as const) await withdrawConsent(props.person, channel)
  } catch (reason) {
    problem.value = (reason as Error).message
  }
  // Also after a failure: one of the two channels may have been closed.
  const read = await props.refresh()
  if (!problem.value) {
    if (read) tried.value = trial
    else problem.value = UNREAD
  }
  busy.value = false
}
</script>

<template>
  <div class="trial" role="group" aria-label="Bu kişiyle dene" data-test="trial">
    <div class="row">
      <button v-for="(label, trial) in trialLabel" :key="trial" type="button" :aria-disabled="busy" @click="press(trial)">{{ label }}</button>
      <small>{{ TRIAL_NOTE }}</small>
    </div>
    <p role="status" data-test="trial-said">
      <template v-for="line in lines" :key="line">{{ line + ' ' }}</template>
      <b v-if="problem" data-test="trial-problem">{{ problem }}</b>
    </p>
  </div>
</template>

<style scoped>
.trial{flex:none;margin-top:10px;min-height:112px;font-size:14px;line-height:1.4}
.row{display:flex;flex-wrap:wrap;gap:6px 10px;align-items:center}
button{background:none;border:1px solid var(--ring);border-radius:8px;color:#fff;padding:6px 12px;font-size:14px;font-weight:600}
button:hover{background:var(--pine-2)}
small{flex:1 1 220px;font-size:13px;line-height:1.35;color:var(--on-pine)}
p{margin-top:6px}
</style>
