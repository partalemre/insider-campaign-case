<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue'
import { changeBrief, createCampaign, listCampaigns, type Campaign, type Summary } from '../api'
import { briefOf, followed } from '../brief'
import { summaryLine, timeOf } from '../campaign'
import { hashOf, isLocked, titleOf, type StepName } from '../steps'

// Step 1: the brief. Without a campaign it is the start of the app: the
// field, examples and the earlier campaigns. With one it shows that
// campaign's brief, which can be written anew until the approval: the same
// campaign is then read from the start, and what was answered and written
// for the old words goes with them. Once sending has begun the brief cannot
// be changed at all.
const props = defineProps<{ campaign: Campaign | null }>()
const emit = defineEmits<{ go: [step: StepName]; created: [campaign: number]; rewritten: [campaign: Campaign | null] }>()

// Four different campaigns, in sentences the mock LLM reads too: the sample
// of the case; the hundred best customers, with a period that is proposed
// and a discount that is asked; the loyal ones, where "loyal" is proposed;
// and one by gender that needs nothing more.
const EXAMPLES = [
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
  'En çok alışveriş yapan ilk 100 müşterimize özel, güzel bir indirim yapalım.',
  'Sadık müşterilerimize güzel bir mesaj at.',
  'Bugün kadınlar günü. Kadın müşterilere %10 indirim.',
]

// The brief may be changed in another tab while this step is open (brief.ts).
const draft = ref(briefOf(props.campaign))
const brief = computed({ get: () => draft.value.text, set: (text) => (draft.value = { ...draft.value, text }) })
watch(
  () => props.campaign,
  (now) => now && (draft.value = followed(draft.value, now)),
)
const field = useTemplateRef<HTMLTextAreaElement>('field')
const onItsWay = ref(false)
const problem = ref('')

const locked = computed(() => props.campaign !== null && isLocked(props.campaign))
// Approved for a later hour: the approval can still be taken back.
const waits = computed(() => props.campaign?.status === 'scheduled')
const changed = computed(() => props.campaign !== null && brief.value.trim() !== props.campaign.brief)

// Null until the list has arrived: "no campaigns yet" is said only when the
// server said so.
const past = ref<Summary[] | null>(null)
const pastProblem = ref('')
const now = new Date()

onMounted(() => {
  if (props.campaign) return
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
    emit('created', (await createCampaign({ brief: brief.value })).id)
  } catch (reason) {
    problem.value = (reason as Error).message
    onItsWay.value = false
  }
}

// Sends the changed brief for the version it was typed over. The server reads
// the campaign from the start; an older tab changes nothing.
async function prepareAgain() {
  if (!props.campaign) return
  onItsWay.value = true
  problem.value = ''
  try {
    emit('rewritten', await changeBrief(props.campaign.id, { version: draft.value.version, brief: brief.value }))
  } catch (reason) {
    problem.value = (reason as Error).message
  }
  onItsWay.value = false
}

function write(example: string) {
  brief.value = example
  field.value?.focus()
}
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ campaign ? titleOf('istek', campaign, false) : 'Kime, ne göndermek istiyorsun?' }}</h1>
    <p class="sub">
      {{
        waits
          ? 'Gönderim saatini bekliyor. İsteği değiştirmek için önce onay adımında vazgeç.'
          : locked
            ? 'Gönderim başladı; istek ve mesajlar artık değişmez.'
            : 'Kendi cümlenle yaz. Sen onaylamadan hiçbir şey gönderilmez.'
      }}
    </p>
    <div class="field">
      <textarea ref="field" v-model="brief" aria-label="İsteğin" :readonly="locked"></textarea>
    </div>
    <p v-if="problem" class="problem" role="alert">{{ problem }}</p>

    <template v-if="!campaign">
      <h2>Bir örnekle başla</h2>
      <div class="examples">
        <button v-for="example in EXAMPLES" :key="example" type="button" @click="write(example)">{{ example }}</button>
      </div>

      <h2>Önceki kampanyalar</h2>
      <p v-if="pastProblem" class="quiet-note" role="alert">{{ pastProblem }}</p>
      <p v-else-if="past?.length === 0" class="quiet-note">Henüz kampanya yok.</p>
      <ol v-else-if="past" class="past">
        <li v-for="one in past" :key="one.id">
          <a :href="hashOf(one.id)">
            <time :datetime="one.created_at">{{ timeOf(one.created_at, now) }}</time>
            <span class="said">{{ one.brief }}</span>
            <span class="came">{{ summaryLine(one) }}</span>
          </a>
        </li>
      </ol>
    </template>
  </div>

  <form class="actions" @submit.prevent>
    <template v-if="!campaign">
      <p>İsteğin okunur; kitle ve mesajlar hazırlanır.</p>
      <button class="main" :disabled="!brief.trim() || onItsWay" @click="prepare">Hazırla</button>
    </template>
    <template v-else-if="waits">
      <p></p>
      <button class="main" @click="emit('go', 'onay')">Onaya geç</button>
    </template>
    <template v-else-if="locked">
      <p></p>
      <button class="main" @click="emit('go', 'gonderim')">Gönderimi gör</button>
    </template>
    <template v-else-if="changed">
      <p data-test="rewrites">
        İstek bu kampanyada değişir ve baştan okunur{{
          campaign.answers.length + campaign.texts.length > 0 ? '; cevapların ve yazılmış mesajlar silinir' : ''
        }}.
      </p>
      <button class="main" :disabled="!brief.trim() || onItsWay" @click="prepareAgain">Yeniden hazırla</button>
    </template>
    <template v-else>
      <p></p>
      <button class="main" @click="emit('go', 'kitle')">Kitleye geç</button>
    </template>
  </form>
</template>
