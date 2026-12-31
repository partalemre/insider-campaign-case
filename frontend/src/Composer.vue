<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { eventsPath, getCampaign, getPeople, getVerdicts, type Campaign, type People, type Verdict } from './api'
import { paceOf } from './arrive'
import { useBond } from './bond'
import { mayReplace } from './fresh'
import { count, funnelOf, putOutBy, writerLine } from './campaign'
import { headlineOf, legendOf, sceneOf, sceneStep, stripOf, stripText } from './crowd'
import Crowd from './Crowd.vue'
import { still } from './motion'
import { hashOf, placeInHash, stepsOf, stepToShow, type StepName } from './steps'
import ApprovalStep from './steps/ApprovalStep.vue'
import AudienceStep from './steps/AudienceStep.vue'
import BriefStep from './steps/BriefStep.vue'
import MessagesStep from './steps/MessagesStep.vue'
import SendingStep from './steps/SendingStep.vue'
import TrialButtons from './steps/TrialButtons.vue'
import { isStopping } from './live'
import { mayTry, TRIAL_HINT } from './trial'

// The whole screen: the row of steps, the one step that is open, and beside
// it the customers as dots. The work runs on the server; this screen only
// watches and says which step it wants to see.
const props = defineProps<{ writer: string | null }>()

// The hash is the address: which campaign, and which of its steps.
const address = ref(placeInHash(location.hash))
const onHash = () => (address.value = placeInHash(location.hash))
window.addEventListener('hashchange', onHash)
const id = computed(() => address.value?.campaign ?? null)

const campaign = ref<Campaign | null>(null)
// Why the campaign could not be opened, in the server's words.
const problem = ref('')
// What the campaign makes of each person behind the dots.
const verdicts = ref<Verdict[] | null>(null)
// The customers behind the dots, asked for once. The steps work without
// them; when they cannot be had the pane says so.
const people = ref<People | null>(null)
const peopleProblem = ref(false)
getPeople().then(
  (got) => (people.value = got),
  () => (peopleProblem.value = true),
)

// The chosen dot: the person's place in the list, and whether they are
// pinned. Who they are is written in the strip under the dots, which is
// always there, so nothing jumps while the pointer walks the dots.
const picked = ref(-1)
const pinned = ref(false)
function release() {
  picked.value = -1
  pinned.value = false
}

// While a plan is being read one phrase at a time: how many of its rows are
// on the screen so far. Null when nothing is being read: everything is there.
const revealed = ref<number | null>(null)
let nextRule = 0
// The campaign this screen has just created; 0 for none. Only its rules are
// shown being read one by one: a campaign opened later, or after a reload, is
// shown as it is.
let justCreated = 0
const showOut = ref(false)

// Every event of the stream is the whole view again, so the screen just
// replaces what it shows, and the browser reconnects by itself. The view is
// also asked for once: a stream cannot say "there is no such campaign".
//
// A view comes from the stream, from that first question, or as the answer
// to something a step asked for, and they can arrive out of order. All of
// them go through take: a view older than the one on the screen is dropped
// (fresh.ts), so neither a text nor a number ever goes back.
let events: EventSource | null = null
function take(view: Campaign | null) {
  if (view && id.value === view.id && mayReplace(campaign.value, view)) campaign.value = view
}
watch(
  id,
  (now) => {
    events?.close()
    events = null
    campaign.value = null
    verdicts.value = null
    problem.value = ''
    stopReading()
    showOut.value = false
    release()
    if (now === null) return
    events = new EventSource(eventsPath(now))
    events.addEventListener('campaign', (event) => take(JSON.parse(event.data)))
    getCampaign(now).then(take, (reason: Error) => id.value === now && (problem.value = reason.message))
  },
  { immediate: true },
)
onUnmounted(() => {
  events?.close()
  stopReading()
  window.removeEventListener('hashchange', onHash)
})

const step = computed<StepName>(() => {
  if (!address.value) return 'istek'
  return campaign.value ? stepToShow(campaign.value, address.value.step) : (address.value.step ?? 'kitle')
})
const go = (to: StepName) => id.value !== null && (location.hash = hashOf(id.value, to))
const toStart = () => (location.hash = '')

// An address without a step gets the step the campaign is on, once: from
// then on the screen stays where the marketer is, also when the campaign
// moves on, and a reload opens the same step.
watch(campaign, (now) => {
  if (now && address.value && address.value.step === null) {
    history.replaceState(null, '', hashOf(now.id, stepToShow(now, null)))
    onHash()
  }
})
function created(campaign: number) {
  justCreated = campaign
  location.hash = hashOf(campaign, 'kitle')
}

// The brief of this campaign was written anew: its plan is read out again,
// a phrase at a time, as for a campaign that was just asked for.
function rewritten(view: Campaign | null) {
  if (id.value === null) return
  justCreated = id.value
  take(view)
  go('kitle')
}

// --- The people of this campaign ---

// Whether the verdicts on the screen were asked for when the campaign's
// messages were already written. Until then the sending step claims nothing
// about anybody's message (stripOf).
const verdictsAfterApproval = ref(false)
async function readVerdicts(): Promise<boolean> {
  const of = campaign.value
  if (!of?.audience) {
    verdicts.value = null
    return false
  }
  const got = await getVerdicts(of.id).catch(() => null)
  if (id.value !== of.id || !got) return false
  verdicts.value = got
  verdictsAfterApproval.value = of.status === 'sending' || of.status === 'done'
  return true
}
// One question at a time. A question that comes while another is on its way
// is asked once that one is back, and answers everybody who came meanwhile:
// a large campaign changes many times a second, and questions that pile up
// come back late, long after the sending is over. The answer says whether
// what is on the screen is now at least as new as the question.
let onWay: Promise<boolean> | null = null
let next: Promise<boolean> | null = null
function askVerdicts(): Promise<boolean> {
  if (onWay === null) {
    onWay = readVerdicts().finally(() => (onWay = null))
    return onWay
  }
  next ??= onWay.then(() => {
    next = null
    return askVerdicts()
  })
  return next
}
// They are asked for when the audience becomes known and when the state
// changes; while messages go out, again and again, but not at every event.
watch([() => campaign.value?.id, () => campaign.value?.audience != null, () => campaign.value?.status], askVerdicts)
let soon = 0
watch(
  () => JSON.stringify(campaign.value?.sending),
  () => {
    if (campaign.value?.status !== 'sending' || soon) return
    soon = window.setTimeout(() => {
      soon = 0
      askVerdicts()
    }, 600)
  },
)

// The plan of a campaign the marketer has just asked for is read one phrase
// at a time: its row opens, and the crowd narrows with it; what is not a row
// (a question, the unused words) comes last. The whole takes three seconds
// at most (paceOf), and a click or a key ends it at once. Without motion,
// and for a campaign opened later, everything is simply there.
const rows = computed(() => (campaign.value ? funnelOf(campaign.value) : []))
watch(
  () => (campaign.value && campaign.value.status !== 'understanding' ? campaign.value.id : 0),
  (planned) => {
    if (!planned) return
    if (justCreated === planned && !still.value && step.value === 'kitle' && campaign.value?.status !== 'failed') {
      revealed.value = 0
      nextRule = window.setTimeout(readOn, paceOf(rows.value.length).first)
    }
    justCreated = 0
  },
)
function readOn() {
  nextRule = 0
  if (revealed.value === null) return
  if (revealed.value >= rows.value.length) return void (revealed.value = null)
  revealed.value++
  nextRule = window.setTimeout(readOn, paceOf(rows.value.length).each)
}
// How many of the rules that narrow the crowd have been read; null when all.
const readSteps = computed(() =>
  revealed.value === null ? null : rows.value.slice(0, revealed.value).filter((row) => row.left !== null).length,
)
function stopReading() {
  window.clearTimeout(nextRule)
  nextRule = 0
  revealed.value = null
}
watch(step, async (now, before) => {
  // Another step lays the dots anew: the person chosen on the last one is let go.
  release()
  if (now !== 'kitle') {
    stopReading()
    showOut.value = false
  }
  // The heading of the new step takes the focus, so a keyboard and a screen
  // reader start where the eye does.
  if (before === undefined) return
  toHeading()
})
// A step that opens before its campaign has been read (right after
// "Hazırla") has no heading yet. It takes the focus when it comes, unless
// the person has gone somewhere else meanwhile.
let owed = false
async function toHeading() {
  await nextTick()
  const heading = document.querySelector<HTMLElement>('.work h1')
  owed = heading === null
  heading?.focus({ preventScroll: true })
}
watch(
  () => campaign.value !== null,
  (there) => {
    if (there && owed && (document.activeElement ?? document.body) === document.body) toHeading()
  },
)

// --- What the pane of dots shows and says ---

const bond = useBond(() => campaign.value)
// How many people the phrase or the row under the pointer put out; null
// when the pointer is on none, or while the rules are still being read.
const putOut = computed(() =>
  step.value === 'kitle' && revealed.value === null ? putOutBy(campaign.value?.audience ?? null, bond.rule()) : null,
)
// A person counted as having bought may no longer fit; while they are pinned
// their dot stays, so that the strip can say what it means.
const keep = computed(() => (pinned.value && (verdicts.value?.[picked.value]?.failed.length ?? 0) > 0 ? picked.value : -1))
const scene = computed(() =>
  sceneOf(people.value?.people ?? [], verdicts.value, {
    step: sceneStep(step.value, verdictsAfterApproval.value),
    revealed: readSteps.value,
    rules: campaign.value?.audience?.steps.map((one) => one.rule) ?? [],
    showOut: showOut.value,
    keep: keep.value,
  }),
)
const crowd = useTemplateRef<{ focus: () => void }>('crowd')
const person = computed(() => people.value?.people[picked.value] ?? null)
const strip = computed(() =>
  person.value
    ? stripOf(
        person.value,
        verdicts.value?.[picked.value] ?? null,
        step.value,
        campaign.value?.rules ?? [],
        verdictsAfterApproval.value,
        campaign.value !== null && isStopping(campaign.value),
      )
    : null,
)
// Two trials with the chosen person. Their room is kept under the strip while
// a step offers them, so the dots do not move when somebody is chosen.
const trials = computed(() => mayTry(step.value) && people.value !== null && verdicts.value !== null)
const nameOf = (place: number) => people.value?.people[place]?.first_name || 'Adsız'
function letGo() {
  release()
  crowd.value?.focus()
}

// How many customers there are; null until the server has said it. The pane
// shows no number before that: "0 customers" would be a claim.
const total = computed(() => campaign.value?.audience?.total ?? people.value?.total ?? null)
const headline = computed(() => {
  if (total.value === null) return null
  if (readSteps.value === 0) return { n: total.value, text: 'müşterin var' }
  const steps = campaign.value?.audience?.steps
  const left = readSteps.value === null || !steps ? null : steps[readSteps.value - 1]!.left
  return headlineOf(step.value, campaign.value, total.value, left)
})
const legend = computed(() => legendOf(step.value, campaign.value, people.value?.per_dot ?? 1))
// "Show those put out" is there only when somebody was.
const canShowOut = computed(
  () =>
    step.value === 'kitle' &&
    verdicts.value !== null &&
    revealed.value === null &&
    (campaign.value?.audience?.matching ?? 0) < (campaign.value?.audience?.total ?? 0),
)

// The big number counts up or down to its new value, unless motion is not
// wanted. The first number is simply there: nothing changed yet.
const counted = ref<number | null>(null)
let counting = 0
watch(
  () => headline.value?.n ?? null,
  (to) => {
    cancelAnimationFrame(counting)
    const from = counted.value
    if (to === null || from === null || still.value) return void (counted.value = to)
    const began = performance.now()
    const tick = (at: number) => {
      // The time of a frame may lie before the moment it was asked for.
      const done = Math.min(1, Math.max(0, at - began) / 600)
      counted.value = Math.round(from + (to - from) * (1 - (1 - done) ** 3))
      if (done < 1) counting = requestAnimationFrame(tick)
    }
    counting = requestAnimationFrame(tick)
  },
  { immediate: true },
)

const steps = computed(() => stepsOf(campaign.value, step.value))
</script>

<template>
  <header class="top">
    <p class="product">
      <strong>Smart Campaign Composer</strong>
      <small v-if="writer !== null" class="writer">{{ writerLine(writer) }}</small>
    </p>
    <ol class="steps" aria-label="Adımlar">
      <li v-for="(one, i) in steps" :key="one.name" :class="one.state">
        <button
          type="button"
          :disabled="!one.open || id === null"
          :aria-current="one.state === 'now' ? 'step' : undefined"
          :aria-label="`${i + 1} ${one.label} ${one.note}`.trim()"
          @click="go(one.name)"
        >
          <!-- The button is called by all it can show, number first: a narrow
               screen hides the word or the note, and somebody who speaks to
               the screen says what they see. -->
          <i>{{ i + 1 }}</i> <b>{{ one.label }}</b> <small>{{ one.note }}</small>
        </button>
      </li>
    </ol>
    <button v-if="id !== null" type="button" class="new" @click="toStart">Yeni kampanya</button>
  </header>

  <main
    class="stage"
    :data-status="campaign?.status"
    :data-step="step"
    :data-reading="revealed === null ? undefined : revealed"
    @pointerdown.capture="revealed !== null && stopReading()"
    @keydown.capture="revealed !== null && stopReading()"
  >
    <section class="work">
      <BriefStep
        v-if="step === 'istek' && (id === null || campaign)"
        :key="id ?? 0"
        :campaign="campaign"
        @go="go"
        @created="created"
        @rewritten="rewritten"
      />
      <template v-else-if="campaign">
        <AudienceStep
          v-if="step === 'kitle'"
          :campaign="campaign"
          :bond="bond"
          :revealed="revealed"
          @go="go"
          @asked="(asked) => (take(asked), go('mesajlar'))"
          @said="take"
        />
        <MessagesStep
          v-else-if="step === 'mesajlar'"
          :campaign="campaign"
          :person="pinned ? person : null"
          @go="go"
          @release="release"
          @changed="take"
        />
        <ApprovalStep
          v-else-if="step === 'onay'"
          :campaign="campaign"
          @go="go"
          @approved="(approved) => (take(approved), go('gonderim'))"
          @changed="take"
        />
        <SendingStep v-else :campaign="campaign" @fresh="toStart" @stopped="take" />
      </template>
      <div v-else-if="problem" class="inner">
        <h1 tabindex="-1">Kampanya açılamadı</h1>
        <p class="sub">{{ problem }}</p>
      </div>
    </section>

    <aside class="crowd" aria-label="Müşteriler">
      <div class="head">
        <template v-if="headline && counted !== null">
          <b data-test="headline">{{ count(counted) }}</b>
          <span>
            {{ headline.text }}
            <strong v-if="putOut !== null" data-test="put-out">{{ count(putOut) }} kişiyi bu söz eledi</strong>
          </span>
        </template>
        <button v-if="canShowOut" type="button" class="toggle" :aria-pressed="showOut" @click="showOut = !showOut">
          {{ showOut ? 'Elenenleri gizle' : 'Elenenleri göster' }}
        </button>
      </div>
      <Crowd
        v-if="people"
        ref="crowd"
        v-model:chosen="picked"
        v-model:pinned="pinned"
        :scene="scene"
        :people="people.people.length"
        :name="nameOf"
      />
      <p v-else class="no-dots">{{ peopleProblem ? 'Müşteri noktaları yüklenemedi; sayılar yine doğru.' : '' }}</p>
      <div class="foot" :style="{ '--rows': Math.max(3, strip?.lines.length ?? 0, campaign?.audience?.steps.length ?? 0) }" :class="{ tries: trials }">
        <div v-if="strip" class="person" data-test="person">
          <div>
            <b>{{ strip.name }}</b>
            <span class="who">{{ strip.who }}<br />{{ strip.where }}<br />{{ strip.shop }}</span>
          </div>
          <ul class="lines">
            <li v-for="(line, i) in strip.lines" :key="i" :class="{ fits: line.fits === true, fails: line.fits === false }">
              <svg v-if="line.fits !== null" viewBox="0 0 16 16" aria-hidden="true">
                <path :d="line.fits ? 'M2.5 8.5l3.5 3.5 7.5-8' : 'M3.5 3.5l9 9m0-9l-9 9'" />
              </svg>
              <span v-else></span>
              <span><span v-if="line.fits !== null" class="hidden">{{ line.fits ? 'Uyuyor: ' : 'Uymuyor: ' }}</span>{{ line.text }}</span>
            </li>
          </ul>
          <div>
            <p class="status">{{ strip.status }}</p>
            <ul class="gets">
              <li v-for="channel in strip.channels" :key="channel.text"><i :class="channel.swatch"></i><span>{{ channel.text }}</span></li>
            </ul>
            <span v-if="strip.note" class="who">{{ strip.note }}</span>
          </div>
          <button v-if="pinned" type="button" class="release" @click="letGo">Bırak</button>
        </div>
        <ul v-else class="legend">
          <li v-for="key in legend" :key="key.text"><i :class="key.swatch"></i><span><b v-if="key.n">{{ key.n }}</b> {{ key.text }}</span></li>
        </ul>
        <template v-if="trials && campaign">
          <TrialButtons
            v-if="pinned && person && verdicts?.[picked]"
            :key="person.id"
            :campaign="campaign"
            :person="person.id"
            :verdict="verdicts[picked]!"
            :refresh="askVerdicts"
          />
          <p v-else-if="!strip" class="trial-hint" data-test="trial-hint">{{ TRIAL_HINT }}</p>
        </template>
      </div>
      <!-- A pinned person is read out; one the pointer only passes over is not. -->
      <p class="hidden" aria-live="polite">{{ pinned && strip ? stripText(strip) : '' }}</p>
    </aside>
  </main>
</template>

<style scoped>
.tries .person{flex:1 0 auto;height:auto}
/* The room of the strip and that of the trial under it. A long sentence may
   take more; on a phone the foot is as tall as what is in it. */
@media (min-width:861px){
  .tries{height:auto;min-height:calc(24px + var(--rows,3) * var(--row) + 148px)}
}
.trial-hint{margin-top:10px;font-size:14px;color:var(--on-pine)}
</style>
