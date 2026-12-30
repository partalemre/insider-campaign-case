<script setup lang="ts">
import { computed, ref } from 'vue'
import { startWriting, type Campaign } from '../api'
import type { Bond } from '../bond'
import BriefText from '../BriefText.vue'
import { count, emptiedBy, funnelOf } from '../campaign'
import { furthest, titleOf, type StepName } from '../steps'

// Step 2: who. The brief, and under it one row for every phrase that decides
// who gets the message: how the system read it and how many people are left
// after it. A row and its words light up together.
const props = defineProps<{
  campaign: Campaign
  bond: Bond
  // While the rules are being read one by one: how many count so far. Null
  // when nothing is being read.
  revealed: number | null
}>()
const emit = defineEmits<{ go: [step: StepName]; asked: [campaign: Campaign] }>()

const rows = computed(() => funnelOf(props.campaign))
const emptied = computed(() => (props.campaign.audience ? emptiedBy(props.campaign.audience) : 0))
const emptiedWords = computed(() => rows.value.find((row) => row.emptied)?.words ?? '')
// The numbers of the rules read so far, for the brief; null when all are.
const read = computed(() =>
  props.revealed === null ? null : (props.campaign.audience?.steps.slice(0, props.revealed).map((step) => step.rule) ?? []),
)
// A row waits while its rule has not been read yet.
const waits = (nth: number) => props.revealed !== null && nth >= props.revealed
const hasMessageWords = computed(() => props.campaign.rules.some((rule) => rule.scope === 'message'))
const sent = computed(() => props.campaign.sending !== null)
const canGoOn = computed(() => furthest(props.campaign) !== 'kitle')
// The audience is known and somebody is in it: the texts can be asked for.
const canAsk = computed(() => props.campaign.status === 'chosen' && (props.campaign.audience?.matching ?? 0) > 0)

const asking = ref(false)
// What the server said when it did not start the texts.
const refusal = ref('')

// "This is the audience I meant": only now are the texts written. The server
// starts them once, however often it is asked.
async function ask() {
  asking.value = true
  refusal.value = ''
  try {
    emit('asked', await startWriting(props.campaign.id))
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  asking.value = false
}

</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('kitle', campaign, revealed !== null) }}</h1>
    <p v-if="campaign.status === 'failed'" class="sub">{{ campaign.error }}</p>
    <p v-else-if="emptied && revealed === null" class="sub" data-test="emptied">
      “{{ emptiedWords }}” sözünden sonra kimse kalmadı. Mesaj yazılacak kimse olmadığı için devam edilemez; isteği
      oradan düzeltebilirsin.
    </p>
    <p v-else class="sub">Her söz kalabalığı biraz daha daraltır.</p>

    <BriefText :plan="campaign" :bond="bond" :read="read" :emptied="revealed === null ? emptied : 0" />

    <ol v-if="rows.length > 0" class="funnel">
      <li
        v-for="(row, i) in rows"
        :key="i"
        :class="[row.kind, { waits: waits(i), over: bond.lit(row.place), emptied: row.emptied && revealed === null }]"
        tabindex="0"
        v-on="bond.on(row.place)"
      >
        <span class="reading">
          <b>{{ row.reading }}</b>
          <q>{{ row.words }}</q>
        </span>
        <template v-if="row.left !== null && !waits(i)">
          <span class="left" data-test="left">{{ count(row.left) }}</span>
          <span class="bar"><i :style="{ width: `${row.share}%` }"></i></span>
          <span v-if="row.emptied && revealed === null" class="why">Bu sözden sonra kimse kalmadı.</span>
        </template>
      </li>
    </ol>
    <p v-if="hasMessageWords && campaign.audience" class="quiet-note">
      Altı noktalı sözler kitleyi değil, mesajı belirliyor.
    </p>

    <div v-if="campaign.status === 'asking'" class="question">
      <p v-for="(question, i) in campaign.questions" :key="i">{{ question }}</p>
      <small>Bu adımda soruya ekrandan cevap verilemiyor. İsteği daha açık yazıp yeniden hazırla.</small>
    </div>
  </div>

  <div class="actions">
    <template v-if="canAsk">
      <button type="button" class="second" @click="emit('go', 'istek')">İsteği düzelt</button>
      <p :role="refusal ? 'alert' : undefined">{{ refusal || 'Mesajlar, sen geçince yazılmaya başlar.' }}</p>
      <button type="button" class="main" :disabled="asking" @click="ask">Mesajlara geç</button>
    </template>
    <template v-else-if="canGoOn">
      <button type="button" class="second" @click="emit('go', 'istek')">{{ sent ? 'İsteğe dön' : 'İsteği düzelt' }}</button>
      <p>{{ campaign.status === 'writing' ? 'Mesajlar şu an yazılıyor; geçersen yazılırken görürsün.' : '' }}</p>
      <button type="button" class="main" @click="emit('go', 'mesajlar')">Mesajlara geç</button>
    </template>
    <template v-else-if="campaign.status === 'understanding'">
      <p>İstek okununca kitle burada görünür.</p>
      <button type="button" class="main" disabled>Mesajlara geç</button>
    </template>
    <template v-else>
      <p></p>
      <button type="button" class="main" @click="emit('go', 'istek')">İsteği düzelt</button>
    </template>
  </div>
</template>
