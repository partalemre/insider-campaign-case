<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { askSecond, backText, changeText, getPersonTexts, previewText, reviseText, type Campaign, type Channel, type Claim, type Edit, type Person, type PersonTexts, type Preview, type TextKey } from '../api'
import ClaimText from '../ClaimText.vue'
import { draftOf, dropDraft, dropWish, follow, openDraft, openWish, overtaken, rebase, typeDraft, typeWish, unsaved, unsent, wishOf } from '../drafts'
import SaidText from '../SaidText.vue'
import { markRead, setWritingSecond, textsOf, unread as notRead, writingSecond } from '../second'
import SecondText from '../SecondText.vue'
import { partsLine } from '../sms'
import { noteOf, restsOn, sameClaim } from '../sources'
import { rateOf, sharedStart, shownAfter, swappedOf, typedOf, typedOn } from '../arrive'
import { blockedLine, correctedLine, stopsIn, stopsNote } from '../campaign'
import { still } from '../motion'
import { titleOf, type StepName } from '../steps'

// Step 3: what. The SMS as it looks on a phone and the e-mail as it looks in
// an inbox. A text that is written while this step is open is typed onto
// the screen a letter at a time: the server sends it in pieces of any size,
// the screen queues what has arrived and types it, faster when more waits
// (arrive.ts), with the caret where it types: the SMS, then the subject,
// then the body. A letter that has not arrived is never shown, and the way
// on opens when the typing is done. A text that was already written when
// the step opened, and every text for a person who asked for less motion,
// is simply there. The body is shown as the server filled it in: for a recipient with
// a name, for one with no name on record, or for the person whose dot the
// marketer pinned. A channel that is closed to that person is shown faint,
// with the reason.
//
// Beside a text that stands whole: the words that rest on the marketer's own
// are underlined and light them above (sources.ts), a box takes a wish about
// how it should sound, the text before it can be taken back, and a line says
// how many parts an operator may count the SMS as.
//
// With a second text (an A/B test) this step shows one of the two at a time;
// everything below is about the one that is shown.
const props = defineProps<{
  campaign: Campaign
  // The person whose dot is pinned; null for none.
  person: Person | null
}>()
const emit = defineEmits<{ go: [step: StepName]; release: []; changed: [campaign: Campaign] }>()

// Which of the two texts is shown, and what stands beside it.
const side = ref<'first' | 'second'>('first')
const onSide = computed(() => (side.value === 'second' && props.campaign.second) || props.campaign)
const texts = computed(() => onSide.value.texts)
// The other one than the pinned person gets lets their dot go.
function show(which: 'first' | 'second') {
  side.value = which
  if (whose.value === 'person') choose('named')
}

// Whose message is shown: a sample with a name, one without, or the pinned person.
const whose = ref<'named' | 'nameless' | 'person'>('named')
// The texts as the pinned person gets them, as the server says.
const theirs = ref<PersonTexts | null>(null)
let asked = 0
watch(
  // Asked again when the texts change, so a text that is still being written grows here too.
  [() => props.person?.id, () => JSON.stringify([textsOf(props.campaign).map((one) => [one.subject, one.body]), props.campaign.list?.at])],
  async ([id]) => {
    if (id === undefined) {
      theirs.value = null
      if (whose.value === 'person') whose.value = 'named'
      return
    }
    whose.value = 'person'
    // Only the answer to the latest question counts: while a text grows the
    // answers may come back out of order.
    const mine = ++asked
    const got = await getPersonTexts(props.campaign.id, id as number).catch(() => null)
    if (mine === asked && props.person?.id === id) {
      theirs.value = got
      // The text of their half is the one on the screen.
      if (got) side.value = got.second ? 'second' : 'first'
    }
  },
  { immediate: true },
)
// Another choice than the pinned person lets their dot go.
function choose(sample: 'named' | 'nameless') {
  whose.value = sample
  if (props.person) emit('release')
}

const text = (channel: Channel) => texts.value.find((one) => one.channel === channel)
const sms = computed(() => text('sms'))
const email = computed(() => text('email'))
const shown = computed(() => (whose.value === 'person' ? theirs.value : null))
const body = (channel: Channel) => {
  // For the pinned person only what the server said about them is shown:
  // nothing while it is on its way, and never a sample under their name.
  if (whose.value === 'person') return shown.value?.[channel].body ?? ''
  const one = text(channel)
  return one ? (whose.value === 'nameless' ? one.body_nameless : one.body_named) : ''
}
const subject = () => {
  if (whose.value === 'person') return shown.value?.email.subject ?? ''
  return (whose.value === 'nameless' ? email.value?.subject_nameless : email.value?.subject_named) ?? ''
}
const blocked = (channel: Channel) =>
  shown.value && props.person ? blockedLine(props.person.first_name, channel, shown.value[channel].blocked) : ''

// --- Typing ---

// The three pieces in the order they are typed, as they have arrived, and
// whether a piece is whole: no more of it will come.
const pieces = computed(() => {
  // A channel the campaign does not use has nothing to wait for.
  const whole = (channel: Channel) => (text(channel)?.status ?? 'ready') === 'ready'
  return [
    { letters: Array.from(body('sms')), whole: whole('sms') },
    { letters: Array.from(subject()), whole: whole('email') || (email.value?.body ?? '') !== '' },
    { letters: Array.from(body('email')), whole: whole('email') },
  ]
})
const arrived = computed(() => pieces.value.reduce((sum, piece) => sum + piece.letters.length, 0))
// How many letters are on the screen; null when nothing is being typed and
// the texts are shown as they are. Typing starts only for a text that is
// written while this step is open, from what had arrived by then.
const typed = ref<number | null>(
  !still.value && props.campaign.texts.some((one) => one.status === 'writing') ? arrived.value : null,
)
let rate = 0
let frame = 0
// The time of the last frame. It is only ever the time the browser gives a
// frame: that may lie before a performance.now() taken when the frame was
// asked for. The first frame starts the clock and types nothing.
let last: number | null = null
function type(now: number) {
  frame = 0
  if (typed.value === null) return
  if (still.value) return void (typed.value = null)
  rate = rateOf(rate, arrived.value - typed.value)
  // The whole time since the last frame, however late this one is: on a
  // machine that is held up the letters come in larger steps, and the text
  // still is not behind what has arrived.
  typed.value = typedOn(typed.value, arrived.value, rate, now - (last ?? now))
  last = now
  // Done when everything is whole and typed.
  if (pieces.value.every((piece) => piece.whole) && typed.value >= arrived.value) return void (typed.value = null)
  frame = requestAnimationFrame(type)
}
if (typed.value !== null) frame = requestAnimationFrame(type)
onUnmounted(() => cancelAnimationFrame(frame))
// A text that the check refused stays on the screen while the model corrects
// it, and says so. When the correction comes, the text is not typed again:
// the sentences that changed change where they stand (shownAfter), and are
// marked for a moment. The typing never goes back to an earlier letter.
const checking = (channel: Channel) => (text(channel)?.checking ?? false) && (typed.value === null || typed.value >= arrived.value)
// For each of the three pieces, which of its sentences a correction changed.
const swapped = ref<boolean[][]>([[], [], []])
// The text that the marketer has just had changed, or taken back: what
// changed in it is marked as a correction is.
let revised: Channel | null = null
watch([pieces, whose, side], ([now, who, which], [before, whoBefore, whichBefore]) => {
  // Another reader, or the other version, is another text, not a correction.
  if (which !== whichBefore || who !== whoBefore || who === 'person') return void (swapped.value = [[], [], []])
  let start = 0
  for (let i = 0; i < now.length; i++) {
    const was = before[i]!.letters
    const is = now[i]!.letters
    if (sharedStart(was, is) < was.length) {
      const channel = i === 0 ? 'sms' : 'email'
      const shown = typed.value === null ? was.length : Math.max(0, Math.min(was.length, Math.floor(typed.value) - start))
      const after = shownAfter(shown, was, is)
      // Marked only when the server says the check corrected this text, or
      // when the marketer asked for the change.
      const fixed = (channel === revised || (text(channel)?.corrected.length ?? 0) > 0) && after === is.length
      swapped.value[i] = fixed ? swappedOf(was.slice(0, shown).join(''), is.join('')) : []
      // While the texts are typed only one of them changes at a time.
      if (typed.value !== null) return void (typed.value = start + after)
    }
    start += is.length
  }
  revised = null
})
// The first finding that stands in the way, brought into view.
const stopping = computed(() => (stopsIn(props.campaign.texts) ? 'first' : stopsIn(props.campaign.second?.texts ?? []) ? 'second' : null))
async function toFinding() {
  if (stopping.value && stopping.value !== side.value) show(stopping.value)
  await nextTick()
  const where = document.querySelector<HTMLElement>(`[data-test="checked-${stopsIn(texts.value)}"] .findings li.stops`)
  where?.scrollIntoView({ block: 'center', behavior: still.value ? 'auto' : 'smooth' })
  where?.querySelector<HTMLElement>('button')?.focus({ preventScroll: true })
}
const onScreen = computed(() =>
  typed.value === null
    ? { texts: pieces.value.map((piece) => piece.letters.join('')), caret: -1 }
    : typedOf(pieces.value, typed.value),
)
// Without typing the caret stands in the text the server is writing.
const beingWritten = computed(() => props.campaign.texts.find((one) => one.status === 'writing')?.channel)
const caret = computed(() => {
  if (typed.value !== null) return (['sms', 'subject', 'email'] as const)[onScreen.value.caret] ?? null
  return beingWritten.value === 'email' ? (email.value?.body ? 'email' : 'subject') : (beingWritten.value ?? null)
})
const waits = (channel: Channel) => text(channel)?.status === 'writing' && caret.value === 'sms' && channel !== 'sms'
const sent = computed(() => props.campaign.sending !== null)
// Approved for a later hour: the texts are only shown (decision 60).
const scheduled = computed(() => props.campaign.status === 'scheduled')
const ready = computed(() => ((props.campaign.status === 'ready' || scheduled.value) && typed.value === null) || sent.value)

// --- What the check found, and the marketer's own hand ---

// A text can be changed, and a finding accepted, while the campaign waits
// for approval and nothing is being typed. The server checks and decides;
// this only sends what the marketer did and shows what came back.
const canChange = computed(() => props.campaign.status === 'ready' && typed.value === null)
const saving = ref(false)
// What the server said when it did not store a text.
const refusal = ref('')
// The text it was said about: it stands under that text only.
const refusedAt = ref<TextKey | null>(null)

// A text the marketer is changing is a draft of this tab (drafts.ts): it
// outlives this step, so going on, going back or a refusal loses nothing.
// It is stored for the version its text was read in: a tab that shows an
// older text stores nothing over a newer one.
const draft = (key: TextKey) => draftOf(props.campaign.id, key)
watch(() => props.campaign, follow, { immediate: true })
// The texts that were changed and not stored: with one the campaign does
// not go on to the approval.
const pending = computed(() =>
  writingSecond(props.campaign.id)
    ? 'İkinci metin yazılıyor: bitince devam edebilirsin.'
    : unsaved(props.campaign.id).length > 0
    ? 'Kaydetmediğin bir metin var: önce kaydet ya da vazgeç.'
    : unsent(props.campaign.id).length > 0
      ? 'Göndermediğin düzeltme var: gönder ya da vazgeç.'
      : props.campaign.second?.problem
        ? 'A ile B birbirine uymuyor: yukarıda birini seç.'
        : '',
)
// A draft as two customers would get it, as the server filled it in.
const previews = ref<Partial<Record<TextKey, Preview>>>({})
function edit(key: TextKey) {
  openDraft(props.campaign, key)
  refusal.value = ''
}
function giveUp(key: TextKey) {
  dropDraft(props.campaign.id, key)
  delete previews.value[key]
  refusal.value = ''
}
// One request at a time; what comes back is shown, what is refused is said.
async function doing(key: TextKey, what: () => Promise<void>) {
  saving.value = true
  refusal.value = ''
  refusedAt.value = key
  try {
    await what()
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  saving.value = false
}
const store = (key: TextKey) =>
  doing(key, async () => {
    const mine = draft(key)
    if (!mine) return
    const now = await changeText(props.campaign.id, key, { version: mine.version, subject: mine.subject, body: mine.body, accept: null })
    giveUp(key)
    // Stored. When the server could not read the new view, the stream brings it.
    if (now) emit('changed', now)
  })
const preview = (key: TextKey) =>
  doing(key, async () => {
    const mine = draft(key)
    if (mine) previews.value[key] = await previewText(props.campaign.id, key, { subject: mine.subject, body: mine.body })
  })
const accept = (key: TextKey, accepted: NonNullable<Edit['accept']>) =>
  doing(key, async () => {
    const now = await changeText(props.campaign.id, key, { version: props.campaign.version, subject: '', body: '', accept: accepted })
    if (now) emit('changed', now)
  })
// --- A wish about how a text should sound ---

// The text that is being changed at a wish, and what the server said under
// each text when it changed nothing. The answer comes when the model has
// written; until then nothing else is asked for.
const revising = ref<TextKey | null>(null)
const answered = ref<Partial<Record<TextKey, string>>>({})
async function change(key: TextKey, ask: () => Promise<Campaign | null>) {
  const channel: Channel = key.startsWith('sms') ? 'sms' : 'email'
  saving.value = true
  revising.value = key
  // Said before the answer: the live view may bring the new text first.
  revised = channel
  delete answered.value[key]
  try {
    const now = await ask()
    dropWish(props.campaign.id, key)
    if (now) emit('changed', now)
  } catch (reason) {
    revised = null
    answered.value[key] = (reason as Error).message
  }
  revising.value = null
  saving.value = false
  // The field or the button that had the keyboard was closed meanwhile: it
  // goes on in the same place.
  await nextTick()
  // The answer stands under the box: on a phone the foot of the step would hide it.
  document.querySelector(`[data-test="answered-${channel}"]`)?.scrollIntoView({ block: 'nearest', behavior: still.value ? 'auto' : 'smooth' })
  if (document.activeElement === document.body)
    document.querySelector<HTMLElement>(`[data-test="checked-${channel}"] :is(.rewrite input, .hands button)`)?.focus({ preventScroll: true })
}
const wish = (key: TextKey) => wishOf(props.campaign.id, key)
const sendWish = (key: TextKey) => {
  const mine = wish(key)
  if (mine?.wish.trim()) change(key, () => reviseText(props.campaign.id, key, { version: mine.version, wish: mine.wish }))
}
const takeBack = (key: TextKey) => change(key, () => backText(props.campaign.id, key, props.campaign.version))
function closeWish(key: TextKey) {
  dropWish(props.campaign.id, key)
  delete answered.value[key]
}
async function wishFor(key: TextKey) {
  openWish(props.campaign, key)
  // The box was opened by hand: the marketer types into it next.
  await nextTick()
  document.getElementById(`wish-${key}`)?.focus()
}

// --- A second text (an A/B test) ---

// The model is writing the second texts; what the server said when it did not.
const writing = computed(() => writingSecond(props.campaign.id))
const secondRefusal = ref('')
async function second(what: 'write' | 'keep' | 'remove') {
  saving.value = true
  const asked = props.campaign.id
  setWritingSecond(asked, what === 'write')
  secondRefusal.value = ''
  try {
    const now = await askSecond(props.campaign.id, { version: props.campaign.version, do: what })
    if (now) emit('changed', now)
    // What was just written is read next.
    if (what === 'write') show('second')
  } catch (reason) {
    secondRefusal.value = (reason as Error).message
  }
  setWritingSecond(asked, false)
  saving.value = false
}
// Without a second text there is only one side.
watch(() => props.campaign.second === null, (none) => none && (side.value = 'first'))
// A second text that was never on the screen is not approved: the button of
// the step leads to it first.
watch(
  [side, () => props.campaign.second],
  () => side.value === 'second' && props.campaign.second && markRead(props.campaign),
  { immediate: true },
)
const unread = computed(() => !sent.value && notRead(props.campaign))

// --- What the words of a text rest on ---

// The words the pointer is on, or else the keyboard, in any of the texts.
const over = ref<Claim | null>(null)
const focused = ref<Claim | null>(null)
// Said about a text that stands whole and is going to be read as it stands:
// not about one that is closed to the person it is shown for.
const claims = (channel: Channel) => (typed.value === null && !blocked(channel) ? (noteOf(onSide.value, channel)?.claims ?? []) : [])
const all = computed(() => texts.value.flatMap((one) => claims(one.channel)))
// Every view brings the claims anew: the lit one is the one at the same place.
const lit = computed(() => {
  const at = over.value ?? focused.value
  return (at && all.value.find((claim) => sameClaim(claim, at))) ?? null
})
const earlier = (channel: Channel) => noteOf(onSide.value, channel)?.earlier ?? 0
// The SMS as it goes out, name and way out in it, counted as an operator may.
const parts = computed(() => (typed.value === null && sms.value?.status === 'ready' && !blocked('sms') && body('sms') ? partsLine(body('sms') + sms.value.footer) : ''))

// The findings of a text, once it stands whole on the screen.
const findings = (channel: Channel) => (typed.value === null ? (text(channel)?.findings ?? []) : [])
// The way out that the server adds, shown when the text before it is whole.
const footer = (channel: Channel) =>
  typed.value === null || (caret.value !== 'sms' && (channel === 'sms' || caret.value === null)) ? (text(channel)?.footer.trim() ?? '') : ''
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('mesajlar', campaign, typed !== null) }}</h1>
    <p class="sub">
      {{
        sent
          ? 'Gönderim başladı; mesajlar artık değişmez.'
          : scheduled
            ? 'Gönderim saatini bekliyor. Metni değiştirmek için önce onay adımında vazgeç.'
            : sms && email
              ? 'Müşteri bu iki mesajı böyle görecek.'
              : `Bu kampanya yalnız ${sms ? 'SMS' : 'e-posta'} ile gidiyor; öbür kanal hazırlanmadı.`
      }}
    </p>

    <SaidText :campaign="campaign" :lit="lit" />

    <SecondText :campaign="campaign" :shown="side" :open="canChange && !sent" :busy="saving" @show="show" @ask="second" />
    <p v-if="campaign.second && writing" class="quiet-note" role="status">B yeniden yazılıyor…</p>
    <p v-if="secondRefusal" class="problem" role="alert" data-test="second-refused">{{ secondRefusal }}</p>

    <div class="texts" :class="{ one: !sms || !email }">
      <div v-for="one in texts" :key="one.key" class="checked" :data-test="`checked-${one.channel}`">
        <h2 class="channel">
          <i :class="one.channel"></i>{{ one.channel === 'sms' ? 'SMS' : 'E-posta' }}<small v-if="one.edited">sen yazdın</small>
          <span v-if="checking(one.channel)" :data-test="`checking-${one.channel}`">Kontrol ediliyor</span>
          <span v-else-if="one.channel === 'sms' ? caret === 'sms' : caret === 'subject' || caret === 'email'">yazılıyor</span>
          <span v-else-if="waits(one.channel)">SMS'ten sonra</span>
        </h2>
        <!-- What the check found stands above the text it is about, so that
             what stops the approval is seen before anything else. -->
        <ul v-if="findings(one.channel).length > 0" class="findings">
          <li v-for="found in findings(one.channel)" :key="found.code + found.phrase" :class="{ stops: found.stops, hard: found.hard }">
            <span>{{ found.text }}</span>
            <button
              v-if="found.stops && !found.hard"
              type="button"
              :disabled="saving || !canChange"
              @click="accept(one.key, { code: found.code, phrase: found.phrase })"
            >
              Kabul et
            </button>
            <b v-else-if="found.hard">Düzeltilmeden gönderilemez</b>
            <b v-else-if="found.accepted">Kabul ettin</b>
            <b v-else>Sen yazdın; yalnız hatırlatma</b>
          </li>
        </ul>

        <div v-if="one.channel === 'sms'" class="phone" :class="{ closed: blocked('sms') }">
          <p class="from">Mağazan</p>
          <div class="bubble">
            <p data-test="sms">
              <ClaimText :text="onScreen.texts[0]!" :swapped="swapped[0]!" :claims="claims('sms')" where="body" :lit="lit" says="rests-sms" @over="over = $event" @on="focused = $event" /><span v-if="caret === 'sms' && !checking('sms')" class="caret"></span>
            </p>
            <!-- The way out: code adds it to every message, nobody writes it. -->
            <p v-if="footer('sms')" class="way-out" data-test="sms-footer">{{ footer('sms') }}</p>
          </div>
        </div>
        <div v-else class="mail" :class="{ closed: blocked('email') }">
          <p class="subject" data-test="subject">
            <ClaimText :text="onScreen.texts[1]!" :swapped="swapped[1]!" :claims="claims('email')" where="subject" :lit="lit" says="rests-email" @over="over = $event" @on="focused = $event" /><span v-if="caret === 'subject'" class="caret"></span>
          </p>
          <p class="letter" data-test="email">
            <ClaimText :text="onScreen.texts[2]!" :swapped="swapped[2]!" :claims="claims('email')" where="body" :lit="lit" says="rests-email" @over="over = $event" @on="focused = $event" /><span v-if="caret === 'email' && !checking('email')" class="caret"></span>
          </p>
          <p v-if="footer('email')" class="way-out" data-test="email-footer">{{ footer('email') }}</p>
        </div>
        <!-- What is lit above, for whoever does not see it. -->
        <p v-for="(claim, n) in claims(one.channel)" :id="`rests-${one.channel}-${n}`" :key="n" class="hidden">{{ restsOn(claim) }}</p>
        <!-- What the check changed before the marketer saw the text, and why. -->
        <p v-if="typed === null && correctedLine(one)" class="corrected" :data-test="`corrected-${one.channel}`">{{ correctedLine(one) }}</p>
        <p v-if="blocked(one.channel)" class="blocked" :data-test="`blocked-${one.channel}`">{{ blocked(one.channel) }}</p>

        <form v-if="draft(one.key) && !scheduled" class="rewrite" :data-test="`draft-${one.channel}`" @submit.prevent="store(one.key)">
          <input
            v-if="one.channel === 'email'"
            :value="draft(one.key)!.subject"
            aria-label="E-postanın konusu"
            maxlength="200"
            :disabled="saving"
            @input="typeDraft(campaign.id, one.key, { subject: ($event.target as HTMLInputElement).value })"
          />
          <textarea
            :value="draft(one.key)!.body"
            :aria-label="one.channel === 'sms' ? 'SMS metni' : 'E-postanın metni'"
            rows="4"
            maxlength="3000"
            :disabled="saving"
            @input="typeDraft(campaign.id, one.key, { body: ($event.target as HTMLTextAreaElement).value })"
          ></textarea>
          <p class="quiet-note">
            Ad için başa <code v-pre>{{first_name}}</code> yaz; yalnız bir kez. Ret satırını sistem ekler. Bağlantı ve telefon
            yazılamaz.
          </p>
          <!-- Another tab stored another text meanwhile: both are on the
               screen, and nothing is stored over the other unseen. -->
          <p v-if="overtaken(draft(one.key)!, campaign, one.key)" class="problem" role="alert" data-test="overtaken">
            Bu metin sen yazarken başka bir yerde değişti: kayıtlı yeni hâli yukarıda, senin yazdığın bu kutuda duruyor.
            <button type="button" :disabled="saving" @click="rebase(campaign, one.key)">Yeni hâlini gördüm, benimkini kaydedeceğim</button>
          </p>
          <div v-if="previews[one.key]" class="preview" data-test="preview">
            <p>
              <b>Adı kayıtlı biri</b>
              <span v-if="one.channel === 'email'" class="serif subject">{{ previews[one.key]!.subject_named }}</span>
              <span class="serif">{{ previews[one.key]!.body_named }}{{ previews[one.key]!.footer }}</span>
            </p>
            <p>
              <b>Adı kayıtlı olmayan biri</b>
              <span v-if="one.channel === 'email'" class="serif subject">{{ previews[one.key]!.subject_nameless }}</span>
              <span class="serif">{{ previews[one.key]!.body_nameless }}{{ previews[one.key]!.footer }}</span>
            </p>
            <ul v-if="previews[one.key]!.findings.length > 0">
              <li v-for="found in previews[one.key]!.findings" :key="found.code + found.phrase">
                {{ found.text }} {{ found.hard ? 'Bununla kaydedilmez.' : 'Yalnız hatırlatma.' }}
              </li>
            </ul>
          </div>
          <p v-if="refusal && refusedAt === one.key" class="problem" role="alert" data-test="refused">{{ refusal }}</p>
          <div>
            <button
              type="submit"
              class="save"
              :disabled="saving || !canChange || draft(one.key)!.body.trim() === '' || overtaken(draft(one.key)!, campaign, one.key)"
            >
              Kaydet
            </button>
            <button type="button" :disabled="saving || draft(one.key)!.body.trim() === ''" @click="preview(one.key)">Önizle</button>
            <button type="button" :disabled="saving" @click="giveUp(one.key)">Vazgeç</button>
          </div>
        </form>
        <form v-else-if="canChange && !sent && wish(one.key)" class="rewrite" :data-test="`wish-${one.channel}`" @submit.prevent="sendWish(one.key)">
          <label :for="`wish-${one.key}`">Ne değişsin?</label>
          <input
            :id="`wish-${one.key}`"
            :value="wish(one.key)!.wish"
            maxlength="200"
            placeholder="daha samimi olsun"
            autocomplete="off"
            :disabled="saving"
            @input="typeWish(campaign.id, one.key, ($event.target as HTMLInputElement).value)"
          />
          <p class="quiet-note">Yalnız bu metnin üslubu değişir. Kitle, indirim ve kanal Kitle adımında.</p>
          <p v-if="revising !== one.key && overtaken(wish(one.key)!, campaign, one.key)" class="problem" role="alert" data-test="wish-overtaken">
            Bu metin sen yazarken başka bir yerde değişti: yeni hâli yukarıda.
            <button type="button" :disabled="saving" @click="rebase(campaign, one.key, wish(one.key))">Yeni hâlini gördüm, onu düzelt</button>
          </p>
          <div>
            <button
              type="submit"
              class="save"
              :disabled="saving || wish(one.key)!.wish.trim() === '' || overtaken(wish(one.key)!, campaign, one.key)"
            >
              {{ revising === one.key ? 'Düzeltiliyor…' : 'Düzelt' }}
            </button>
            <button type="button" :disabled="saving" @click="closeWish(one.key)">Vazgeç</button>
          </div>
        </form>
        <div v-else-if="canChange && !sent" class="hands">
          <button type="button" class="hand" :disabled="saving" @click="wishFor(one.key)">Ne değişsin?</button>
          <button type="button" class="pen" :disabled="saving" @click="edit(one.key)">Metni düzenle</button>
          <button v-if="earlier(one.channel) > 0" type="button" class="hand" :disabled="saving" @click="takeBack(one.key)">Eskiye dön</button>
        </div>
        <p v-if="answered[one.key] && !draft(one.key)" class="problem answered" role="alert" :data-test="`answered-${one.channel}`">{{ answered[one.key] }}</p>
        <p v-if="refusal && refusedAt === one.key && !draft(one.key)" class="problem" role="alert">{{ refusal }}</p>
        <p v-if="one.channel === 'sms' && parts" class="counted" data-test="parts">{{ parts }}</p>
      </div>
    </div>

    <fieldset class="whose">
      <legend>Kime böyle görünür?</legend>
      <label><input type="radio" name="whose" :checked="whose === 'named'" @change="choose('named')" />Adı kayıtlı biri</label>
      <label>
        <input type="radio" name="whose" :checked="whose === 'nameless'" @change="choose('nameless')" />Adı kayıtlı olmayan biri
      </label>
      <label v-if="person">
        <input type="radio" name="whose" :checked="whose === 'person'" />{{ person.first_name || 'Adı kayıtlı olmayan biri' }}
        (noktadan seçtin)
      </label>
    </fieldset>
    <p class="quiet-note">Noktalardan birini seç, o kişiye gidecek mesajı gör.</p>
    <!-- Asked for only here: who wants one text is not bothered with two. -->
    <div v-if="canChange && !sent && !campaign.second" class="hands try">
      <button type="button" class="hand" :disabled="saving" data-test="try-second" @click="second('write')">
        {{ writing ? 'İkinci metin yazılıyor…' : 'İkinci bir metin dene (A/B)' }}
      </button>
      <span>Listenin yarısı bu metinleri, öbür yarısı ikincisini alır.</span>
    </div>
  </div>

  <div class="actions">
    <button type="button" class="second" @click="emit('go', 'kitle')">Kitleye dön</button>
    <p data-test="stops">
      {{
        !ready
          ? 'Mesajlar bitince devam edebilirsin.'
          : sent || scheduled
            ? ''
            : pending || stopsNote(textsOf(campaign)) || (unread ? 'B metnini henüz okumadın.' : '')
      }}
    </p>
    <!-- While a finding stands in the way the button leads to it, not on. -->
    <button v-if="ready && !sent && !scheduled && stopping" type="button" class="main" data-test="to-finding" @click="toFinding">
      Bekleyen bulguyu göster
    </button>
    <button v-else-if="ready && unread" type="button" class="main" data-test="to-second" @click="show('second')">B metnini oku</button>
    <button v-else type="button" class="main" :disabled="!ready || (!sent && !scheduled && pending !== '')" @click="emit('go', 'onay')">
      {{ sent || scheduled ? 'Onaya geç' : 'Son kontrole geç' }}
    </button>
  </div>
</template>

<style scoped>
.counted{margin-top:10px;font-size:14px;line-height:1.45;color:var(--soft)}
.try{align-items:center;margin-top:18px}
.try span{font-size:14px;color:var(--soft)}
.rewrite label{font-weight:600}
.answered{scroll-margin-bottom:16px}
.rewrite .quiet-note{margin:0;font-size:14px}
</style>
