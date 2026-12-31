<script setup lang="ts">
import type { Campaign } from './api'
import { NO_WINNER, shareLine } from './second'

// The choice between the first and the second text of a campaign, above the
// texts: which one is shown, how many people get it, and what to do when the
// two do not fit each other any more. Who gets which was settled by the
// server; nothing here changes it.
const props = defineProps<{
  campaign: Campaign
  shown: 'first' | 'second'
  // The marketer can change the texts now, and nothing is on its way.
  open: boolean
  busy: boolean
}>()
const emit = defineEmits<{ show: [which: 'first' | 'second']; ask: [what: 'write' | 'keep' | 'remove'] }>()
const sides = [
  { which: 'first', name: 'A metni' },
  { which: 'second', name: 'B metni' },
] as const
const peopleOf = (which: 'first' | 'second') => shareLine(which === 'first' ? props.campaign.second!.first : props.campaign.second!.other)
</script>

<template>
  <section v-if="campaign.second" class="second-text" data-test="second">
    <fieldset>
      <legend class="hidden">Hangi metin gösterilsin?</legend>
      <label v-for="side in sides" :key="side.which" :class="{ on: shown === side.which }">
        <input type="radio" name="side" :checked="shown === side.which" :disabled="busy" @change="emit('show', side.which)" />
        <span><b>{{ side.name }}</b> <small :data-test="`share-${side.which}`">{{ peopleOf(side.which) }}</small></span>
      </label>
    </fieldset>
    <p v-if="campaign.second.problem" class="problem" role="alert" data-test="second-problem">{{ campaign.second.problem }}</p>
    <p class="note" data-test="no-winner">Kimin hangisini alacağı şimdiden belli; onayla birlikte kesinleşir. {{ NO_WINNER }}</p>
    <div v-if="open" class="hands">
      <button type="button" :disabled="busy" @click="emit('ask', 'write')">B'yi yeniden yazdır</button>
      <button v-if="campaign.second.stale" type="button" :disabled="busy" @click="emit('ask', 'keep')">B böyle kalsın</button>
      <button type="button" :disabled="busy" @click="emit('ask', 'remove')">B'yi kaldır</button>
    </div>
  </section>
</template>

<style scoped>
.second-text{margin-top:20px}
fieldset{display:flex;flex-wrap:wrap;gap:8px;border:0;padding:0;margin:0}
label{display:flex;gap:9px;align-items:center;border:1.5px solid var(--line);border-radius:9px;padding:9px 14px;background:#fff;cursor:pointer}
label.on{border-color:var(--pine);background:var(--read)}
input{accent-color:var(--pine);width:17px;height:17px;margin:0}
small{font-size:14px;color:var(--soft);margin-left:4px}
.note{margin-top:10px;font-size:14px;line-height:1.45;color:var(--soft)}
.hands{display:flex;flex-wrap:wrap;gap:8px;margin-top:10px}
.hands button{margin:0;background:#fff;border:1.5px solid var(--line);border-radius:9px;padding:8px 14px;font-size:15px;font-weight:600;color:var(--ink)}
.hands button:hover:enabled{border-color:var(--pine);background:var(--read)}
.hands button:disabled{opacity:.55}
</style>
