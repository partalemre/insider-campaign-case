<script setup lang="ts">
import { onMounted, ref, useTemplateRef } from 'vue'
import { createCampaign, listCampaigns, type Summary } from './api'
import BriefText from './BriefText.vue'
import { useBond } from './bond'
import { dayOf, hashOf, rowsOf, statusLabel, type Plan } from './campaign'
import RuleRows from './RuleRows.vue'

// The example: the case's own brief, read the way the system reads it. Only
// the phrases that decide the audience are marked, as the line above it says.
const example: Plan = {
  parts: [
    { text: 'Son 30 günde', rules: [1, 2], question: 0 },
    { text: ' ', rules: [], question: 0 },
    { text: 'sepetine ürün ekleyip', rules: [1], question: 0 },
    { text: ' ', rules: [], question: 0 },
    { text: 'alışveriş yapmayan', rules: [2], question: 0 },
    { text: ' ', rules: [], question: 0 },
    { text: "İstanbul'daki kullanıcılara", rules: [3], question: 0 },
    { text: ' %30 indirim hatırlatması gönder. Samimi ama kısa olsun.', rules: [], question: 0 },
  ],
  rules: [
    { scope: 'audience', reading: 'Son 30 günde sepetine en az bir ürün ekledi' },
    { scope: 'audience', reading: 'Son 30 günde hiç sipariş vermedi' },
    { scope: 'audience', reading: 'Şehri İstanbul' },
  ],
  questions: [],
}
const bond = useBond(() => example.parts)

const brief = ref('')
const field = useTemplateRef<HTMLTextAreaElement>('field')
const onItsWay = ref(false)
const problem = ref('')

// Null until the list has arrived: "no campaigns yet" is said only when the
// server said so.
const past = ref<Summary[] | null>(null)
const pastProblem = ref('')

onMounted(() => {
  field.value?.focus()
  listCampaigns().then(
    (list) => (past.value = list),
    (reason: Error) => (pastProblem.value = reason.message),
  )
})

// Sends the brief and goes to the new campaign. The preparation runs on the
// server; this screen does not wait for it.
async function prepare() {
  onItsWay.value = true
  problem.value = ''
  try {
    const created = await createCampaign({ brief: brief.value })
    location.hash = hashOf(created.id)
  } catch (reason) {
    problem.value = (reason as Error).message
    onItsWay.value = false
  }
}

function writeExample() {
  brief.value = example.parts.map((part) => part.text).join('')
  field.value?.focus()
}
</script>

<template>
  <div class="cols">
    <aside class="left">
      <form class="compose" @submit.prevent="prepare">
        <label for="istek">İsteğin</label>
        <textarea
          id="istek"
          ref="field"
          v-model="brief"
          placeholder="Kime, ne göndermek istediğini kendi cümlenle yaz."
        ></textarea>
        <div class="acts">
          <button class="primary" :disabled="!brief.trim() || onItsWay">Kitleyi ve mesajları hazırla</button>
        </div>
        <p v-if="problem" class="problem" role="alert">{{ problem }}</p>
      </form>
      <p class="promise">Sen onaylamadan hiçbir şey gönderilmez.</p>
    </aside>
    <main class="right">
      <section>
        <h2>Bir örnek</h2>
        <p class="sub">
          Bir istek şöyle okunur: kitleyi belirleyen her sözün altı çizilir ve yanına ondan çıkan kural yazılır.
          Belirsiz bir söz tahmin edilmez, sana sorulur.
        </p>
        <div class="example">
          <BriefText :plan="example" :bond="bond" />
          <RuleRows :rows="rowsOf(example, 'audience')" :bond="bond" />
          <button type="button" class="quiet" @click="writeExample">Bu örneği isteğe yaz</button>
        </div>
      </section>
      <section>
        <h2>Önceki kampanyalar</h2>
        <p v-if="pastProblem" class="note" role="alert">{{ pastProblem }}</p>
        <p v-else-if="past?.length === 0" class="note">Henüz kampanya yok.</p>
        <ul v-else-if="past" class="past">
          <li v-for="campaign in past" :key="campaign.id">
            <a :href="hashOf(campaign.id)">
              <span class="said">{{ campaign.brief }}</span>
              <span class="when">{{ dayOf(campaign.created_at) }}</span>
              <span class="state">{{ statusLabel[campaign.status] }}</span>
            </a>
          </li>
        </ul>
      </section>
    </main>
  </div>
</template>
