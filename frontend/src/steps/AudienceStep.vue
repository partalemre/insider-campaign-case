<script setup lang="ts">
import { computed, ref } from 'vue'
import { say, startWriting, type Campaign, type Said } from '../api'
import { keysOf } from '../arrive'
import type { Bond } from '../bond'
import BriefText from '../BriefText.vue'
import { still } from '../motion'
import { acceptLabel, count, emptiedBy, funnelOf, saidAbout, unreachableReason, unusedTitle, waitsForYou } from '../campaign'
import { furthest, isLocked, titleOf, type StepName } from '../steps'

// Step 2: who. The brief, and under it one row for every phrase that decides
// who gets the message or what it promises: how the system read it and how
// many people are left after it. A row and its words light up together.
//
// Where the brief left something open the row says what was chosen for it,
// with up to three other choices to tap. A question has ready answers and a
// field. A tap is sent to the server, which makes the plan again: this
// screen decides nothing itself.
const props = defineProps<{
  campaign: Campaign
  bond: Bond
  // While the plan is being read one phrase at a time: how many rows are on
  // the screen so far. Null when nothing is being read.
  revealed: number | null
}>()
const emit = defineEmits<{ go: [step: StepName]; asked: [campaign: Campaign | null]; said: [campaign: Campaign | null] }>()

const rows = computed(() => funnelOf(props.campaign))
const emptied = computed(() => (props.campaign.audience ? emptiedBy(props.campaign.audience) : 0))
const emptiedWords = computed(() => rows.value.find((row) => row.emptied)?.words ?? '')
// The rows that are on the screen: a row whose turn has not come is not
// there at all. Each has a key, so that after a tap only the rows that
// changed leave and arrive.
const keys = computed(() => keysOf(rows.value))
const shown = computed(() =>
  rows.value.map((row, i) => ({ ...row, key: keys.value[i]! })).slice(0, props.revealed ?? rows.value.length),
)
// The numbers of the rules whose rows are there, for the brief; null when all are.
const read = computed(() =>
  props.revealed === null ? null : shown.value.map((row) => ('rule' in row.place ? row.place.rule : 0)),
)
// A row opens softly when it arrives and closes when it leaves. Nothing
// moves for a person who asked for less motion.
function slide(row: Element, done: () => void, open: boolean) {
  if (still.value || !('animate' in row)) return done()
  const full = { height: getComputedStyle(row).height, paddingTop: getComputedStyle(row).paddingTop, paddingBottom: getComputedStyle(row).paddingBottom, opacity: 1 }
  const none = { height: '0px', paddingTop: '0px', paddingBottom: '0px', opacity: 0 }
  const box = row as HTMLElement
  box.style.overflow = 'hidden'
  const end = () => {
    box.style.overflow = ''
    done()
  }
  row.animate(open ? [none, full] : [full, none], { duration: 320, easing: 'cubic-bezier(.2,.7,.2,1)' }).finished.then(end, end)
}
const hasMessageWords = computed(() => props.campaign.rules.some((rule) => rule.scope !== 'audience'))
// Approved: nothing here can be changed any more.
const locked = computed(() => isLocked(props.campaign))
const canGoOn = computed(() => furthest(props.campaign) !== 'kitle')
// The plan is being made again after something the marketer said.
const again = computed(() => props.campaign.status === 'understanding' && props.campaign.rules.length + props.campaign.questions.length > 0)
// Answers and choices can change until the approval, also after the texts
// were written: the texts and the list of recipients are then thrown away
// with the plan they were made for, and written again for the new one.
const open = computed(() => ['asking', 'chosen', 'writing', 'ready'].includes(props.campaign.status))
// Something on this step can still be changed, and texts would go with it.
const rewrites = computed(
  () =>
    !locked.value &&
    props.campaign.texts.length > 0 &&
    (props.campaign.answers.length > 0 || props.campaign.rules.some((rule) => rule.alternatives.length > 0)),
)
// A proposal of the model that has not been accepted stands in the way; so
// do words that nothing used until the marketer goes on without them, and an
// audience none of whom can be sent a message.
const waitsFor = computed(() => waitsForYou(props.campaign.rules, props.campaign.unused) || unreachableReason(props.campaign.audience))
// The audience is known and somebody is in it: the texts can be asked for.
const canAsk = computed(() => props.campaign.status === 'chosen' && (props.campaign.audience?.matching ?? 0) > 0)

const busy = ref(false)
// What the server said when it did not do what was asked.
const refusal = ref('')
// What is being typed as an answer to each question, by the question's own
// words: by its place, what was typed under the second question stood under
// another one when the first was answered in another tab.
const typed = ref<Record<string, string>>({})

// "This is the audience I meant": only now are the texts written. The server
// starts them once, however often it is asked, and only for the version of
// the campaign that is on this screen.
async function ask() {
  busy.value = true
  refusal.value = ''
  try {
    emit('asked', await startWriting(props.campaign.id, props.campaign.version))
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  busy.value = false
}

// An answer, another choice or an acceptance. The server stores it for the
// version on this screen and makes the plan again.
async function tell(what: Partial<Said>) {
  if (busy.value || !open.value) return
  busy.value = true
  refusal.value = ''
  try {
    emit('said', await say(props.campaign.id, { version: props.campaign.version, question: 0, rule: 0, answer: 0, unused: 0, text: '', ...what }))
    typed.value = {}
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  busy.value = false
}
const ruleOf = (place: object) => ('rule' in place ? (place.rule as number) : 0)
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('kitle', campaign, revealed !== null) }}</h1>
    <!-- What did not work last, while the proposal the marketer had stays. -->
    <p v-if="campaign.status !== 'failed' && campaign.error && !again" class="problem" role="alert" data-test="trouble">{{ campaign.error }}</p>
    <p v-if="campaign.status === 'failed'" class="sub">{{ campaign.error }}</p>
    <p v-else-if="again" class="sub" data-test="again">Dediğine göre yeniden hesaplanıyor…</p>
    <p v-else-if="campaign.status === 'asking' && revealed === null" class="sub">
      Birine dokun ya da kendi cevabını yaz. İsteğin olduğu gibi kalır.
    </p>
    <p v-else-if="emptied && revealed === null" class="sub" data-test="emptied">
      “{{ emptiedWords }}” sözünden sonra kimse kalmadı. Mesaj yazılacak kimse olmadığı için devam edilemez; isteği
      oradan düzeltebilirsin.
    </p>
    <p v-else-if="unreachableReason(campaign.audience) && revealed === null" class="sub" data-test="unreachable">
      {{ unreachableReason(campaign.audience) }}
    </p>
    <p v-else class="sub">Her söz kalabalığı biraz daha daraltır.</p>

    <!-- While the brief is being read for the first time it stands where it will stay, and a slow light passes over it. -->
    <BriefText
      :plan="campaign"
      :bond="bond"
      :read="read"
      :emptied="revealed === null ? emptied : 0"
      :waiting="campaign.status === 'understanding' && !again"
    />

    <TransitionGroup
      v-if="rows.length > 0"
      tag="ol"
      class="funnel"
      :class="{ focus: bond.any() }"
      :css="false"
      @enter="(row, done) => slide(row, done, true)"
      @leave="(row, done) => slide(row, done, false)"
    >
      <li
        v-for="row in shown"
        :key="row.key"
        :class="[row.kind, { over: bond.lit(row.place), emptied: row.emptied && revealed === null }]"
        tabindex="0"
        v-on="bond.on(row.place)"
      >
        <span class="reading">
          <b>{{ row.reading }}</b>
          <q v-if="row.words">{{ row.words }}</q>
        </span>
        <template v-if="row.left !== null">
          <span class="left" data-test="left">{{ count(row.left) }}</span>
          <span class="bar"><i :style="{ width: `${row.share}%` }"></i></span>
          <span v-if="row.emptied && revealed === null" class="why">Bu sözden sonra kimse kalmadı.</span>
        </template>
        <!-- What was chosen because the brief did not say, and what to choose instead. -->
        <div v-if="row.assumed" class="assumed" data-test="assumed">
          <p>{{ row.assumed }}</p>
          <button v-if="row.unconfirmed" type="button" class="accept" :disabled="busy || !open" @click="tell({ rule: ruleOf(row.place) })">
            {{ acceptLabel(campaign.rules[ruleOf(row.place) - 1]!) }}
          </button>
          <button
            v-for="other in row.alternatives"
            :key="other"
            type="button"
            :disabled="busy || !open"
            @click="tell({ rule: ruleOf(row.place), text: other })"
          >
            {{ other }}
          </button>
        </div>
      </li>
    </TransitionGroup>
    <!-- What is not a row comes last, when every row is there. -->
    <Transition name="arrive">
    <div v-if="revealed === null" class="rest">
    <p v-if="hasMessageWords && campaign.audience" class="quiet-note">
      Altı noktalı sözler kitleyi değil, mesajı belirliyor.
    </p>

    <!-- What the marketer answered or chose: it stays, and can be changed with a tap. -->
    <ul v-if="campaign.answers.length > 0" class="said" data-test="said">
      <li v-for="(one, i) in campaign.answers" :key="i">
        <span>{{ saidAbout(one) }}</span>
        <template v-if="one.options.length > 0">
          <button
            v-for="option in one.options"
            :key="option"
            type="button"
            :aria-pressed="option === one.answer"
            :disabled="busy || !open"
            @click="option === one.answer || tell({ answer: i + 1, text: option })"
          >
            {{ option }}
          </button>
        </template>
        <b v-if="!one.options.includes(one.answer)">{{ one.answer }}</b>
        <button v-if="open" type="button" class="back" :disabled="busy" @click="tell({ answer: i + 1 })">Geri al</button>
      </li>
    </ul>

    <form
      v-for="(question, i) in campaign.questions"
      :key="question.text"
      class="question"
      :class="{ over: bond.lit({ question: i + 1 }) }"
      data-test="question"
      v-on="bond.on({ question: i + 1 })"
      @submit.prevent="typed[question.text]?.trim() && tell({ question: i + 1, text: typed[question.text] })"
    >
      <p>{{ question.text }}</p>
      <div class="answers">
        <button
          v-for="answer in question.answers"
          :key="answer"
          type="button"
          :disabled="busy || !open"
          @click="tell({ question: i + 1, text: answer })"
        >
          {{ answer }}
        </button>
        <input v-model="typed[question.text]" :aria-label="`${question.text} Başka bir cevap yaz`" placeholder="Başka bir cevap yaz" maxlength="200" :disabled="busy || !open" />
      </div>
    </form>

    <ul v-if="campaign.unused.length > 0" class="notused" data-test="unused">
      <li v-for="(one, i) in campaign.unused" :key="i">
        <b>{{ unusedTitle(one) }}</b>
        {{ one.why }}
        <div v-if="one.unconfirmed" class="assumed">
          <button type="button" class="accept" :disabled="busy || !open" @click="tell({ unused: i + 1 })">Böyle devam et</button>
        </div>
      </li>
    </ul>
    </div>
    </Transition>
  </div>

  <div class="actions">
    <template v-if="canAsk">
      <button type="button" class="second" @click="emit('go', 'istek')">İsteği düzelt</button>
      <p :role="refusal ? 'alert' : undefined" data-test="note">
        {{ refusal || (unreachableReason(campaign.audience) ? 'Mesaj gidebilecek kimse yok.' : waitsFor) || 'Mesajlar sen geçince yazılır.' }}
      </p>
      <button type="button" class="main" :disabled="busy || waitsFor !== ''" @click="ask">Mesajlara geç</button>
    </template>
    <template v-else-if="canGoOn">
      <button type="button" class="second" @click="emit('go', 'istek')">{{ locked ? 'İsteğe dön' : 'İsteği düzelt' }}</button>
      <p :role="refusal ? 'alert' : undefined" data-test="note">
        {{
          refusal ||
          (rewrites
            ? 'Buradaki bir seçimi değiştirirsen mesajlar silinir ve yeni kitle için yeniden yazılır; elle yazdığın metin de gider.'
            : campaign.status === 'writing'
              ? 'Mesajlar şu an yazılıyor; geçersen yazılırken görürsün.'
              : '')
        }}
      </p>
      <button type="button" class="main" @click="emit('go', 'mesajlar')">Mesajlara geç</button>
    </template>
    <template v-else-if="campaign.status === 'understanding'">
      <p>İstek okununca kitle belli olur.</p>
      <button type="button" class="main" disabled>Mesajlara geç</button>
    </template>
    <template v-else-if="campaign.status === 'asking'">
      <button type="button" class="second" @click="emit('go', 'istek')">İsteği düzelt</button>
      <p :role="refusal ? 'alert' : undefined">
        {{ refusal || (campaign.audience ? 'Soruyu cevaplayınca mesajlara geçebilirsin.' : 'Cevap verince kitle belli olur.') }}
      </p>
      <button type="button" class="main" disabled>Mesajlara geç</button>
    </template>
    <template v-else>
      <p></p>
      <button type="button" class="main" @click="emit('go', 'istek')">İsteği düzelt</button>
    </template>
  </div>
</template>
