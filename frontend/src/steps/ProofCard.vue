<script setup lang="ts">
import { nextTick, ref, useTemplateRef } from 'vue'
import { getProof, type Proof } from '../api'
import { channelName } from '../campaign'
import { agreeLine, PROOF_SOURCE, proofRows, twiceLine } from '../proof'

// How many people got how many messages, asked of the sending service's own
// record once, when the sending is over. When it cannot be read that is
// said: the app's own numbers never stand in for it.
const props = defineProps<{ id: number }>()

const proof = ref<Proof | null>(null)
const problem = ref('')
const busy = ref(false)
const heading = useTemplateRef('heading')

async function load() {
  if (busy.value) return
  busy.value = true
  try {
    proof.value = await getProof(props.id)
    problem.value = ''
  } catch (reason) {
    problem.value = (reason as Error).message
  }
  busy.value = false
}
// The button is gone once the numbers are there: the focus goes to the card.
async function again() {
  await load()
  if (!proof.value) return
  await nextTick()
  heading.value?.focus()
}
load()
</script>

<template>
  <section class="proof" aria-labelledby="proof-heading" data-test="proof">
    <h2 id="proof-heading" ref="heading" tabindex="-1">Kaç kişi kaç mesaj aldı?</h2>
    <p class="from">{{ PROOF_SOURCE }}</p>
    <table v-if="proof">
      <thead>
        <tr>
          <th scope="col">Kanal</th>
          <th scope="col">0 mesaj</th>
          <th scope="col">1 mesaj</th>
          <th scope="col">2 ve üstü</th>
          <th scope="col">En yoğun saniye</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in proofRows(proof)" :key="row.channel">
          <th scope="row">{{ channelName[row.channel] }} <small>{{ row.people }}</small></th>
          <td :data-test="`proof-none-${row.channel}`">{{ row.none }}</td>
          <td :data-test="`proof-one-${row.channel}`">{{ row.one }}</td>
          <td :data-test="`proof-more-${row.channel}`">{{ row.more }}</td>
          <td :data-test="`proof-busiest-${row.channel}`">{{ row.busiest }}</td>
        </tr>
      </tbody>
    </table>
    <div role="status">
      <template v-if="proof">
        <p class="said" data-test="proof-twice">{{ twiceLine(proof) }}</p>
        <p class="said" :class="{ differs: !proof.agrees }" data-test="proof-agrees" :data-agrees="proof.agrees">{{ agreeLine(proof) }}</p>
      </template>
      <p v-else-if="problem" class="said" data-test="proof-problem">{{ problem }}</p>
      <p v-else class="from">Kayıt defteri okunuyor.</p>
    </div>
    <button v-if="problem && !proof" type="button" :aria-disabled="busy" @click="again">Yeniden dene</button>
  </section>
</template>

<style scoped>
.proof{margin-top:28px;border:1px solid var(--line);border-radius:14px;padding:18px 20px}
h2{margin:0;font-size:18px}
h2:focus{outline:0}
.from{margin-top:4px;font-size:15px;color:var(--soft)}
table{width:100%;margin-top:12px;border-collapse:collapse;font-variant-numeric:tabular-nums}
th,td{padding:8px 8px 8px 0;text-align:left;vertical-align:baseline;border-bottom:1px solid var(--line)}
thead th{font-size:14px;font-weight:500;color:var(--soft)}
td{font-weight:650}
small{display:block;font-size:13px;font-weight:500;color:var(--soft)}
.said{margin-top:10px;font-size:15px;font-weight:600}
.differs{border-radius:10px;padding:10px 14px;background:var(--ask-ground)}
button{margin-top:10px;background:#fff;border:1.5px solid var(--ink);border-radius:9px;padding:8px 14px;font-size:15px;font-weight:600}
@media (max-width:480px){
  .proof{padding:14px}
  th,td{padding-right:5px;font-size:14px}
  thead th{font-size:13px}
}
</style>
