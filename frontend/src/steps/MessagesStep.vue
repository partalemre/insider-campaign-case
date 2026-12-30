<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { getPersonTexts, type Campaign, type Channel, type Person, type PersonTexts } from '../api'
import { rateOf, sharedStart, typedOf, typedOn } from '../arrive'
import { blockedLine } from '../campaign'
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
const props = defineProps<{
  campaign: Campaign
  // The person whose dot is pinned; null for none.
  person: Person | null
}>()
const emit = defineEmits<{ go: [step: StepName]; release: [] }>()

// Whose message is shown: a sample with a name, one without, or the pinned person.
const whose = ref<'named' | 'nameless' | 'person'>('named')
// The texts as the pinned person gets them, as the server says.
const theirs = ref<PersonTexts | null>(null)
let asked = 0
watch(
  // Asked again when the texts change, so a text that is still being written grows here too.
  [() => props.person?.id, () => JSON.stringify(props.campaign.texts.map((one) => [one.subject, one.body]))],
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
    if (mine === asked && props.person?.id === id) theirs.value = got
  },
  { immediate: true },
)
// Another choice than the pinned person lets their dot go.
function choose(sample: 'named' | 'nameless') {
  whose.value = sample
  if (props.person) emit('release')
}

const text = (channel: Channel) => props.campaign.texts.find((one) => one.channel === channel)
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
  const whole = (channel: Channel) => text(channel)?.status === 'ready'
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
let last = 0
function type(now: number) {
  frame = 0
  if (typed.value === null) return
  if (still.value) return void (typed.value = null)
  rate = rateOf(rate, arrived.value - typed.value)
  typed.value = typedOn(typed.value, arrived.value, rate, Math.min(100, now - last))
  last = now
  // Done when everything is whole and typed.
  if (pieces.value.every((piece) => piece.whole) && typed.value >= arrived.value) return void (typed.value = null)
  frame = requestAnimationFrame(type)
}
if (typed.value !== null) {
  last = performance.now()
  frame = requestAnimationFrame(type)
}
onUnmounted(() => cancelAnimationFrame(frame))
// When the server replaces a text (it asked the model again), what is typed
// stays only as far as the old and the new agree.
watch(pieces, (now, before) => {
  if (typed.value === null) return
  let start = 0
  for (let i = 0; i < now.length; i++) {
    const same = sharedStart(before[i]!.letters, now[i]!.letters)
    if (same < before[i]!.letters.length) return void (typed.value = Math.min(typed.value, start + same))
    start += now[i]!.letters.length
  }
})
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
const ready = computed(() => (props.campaign.status === 'ready' && typed.value === null) || sent.value)
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('mesajlar', campaign, typed !== null) }}</h1>
    <p class="sub">
      {{ sent ? 'Gönderim başladı; mesajlar artık değişmez.' : 'Müşteri bu iki mesajı böyle görecek.' }}
    </p>

    <div class="texts">
      <div>
        <p class="channel"><i class="sms"></i>SMS<span v-if="caret === 'sms'">yazılıyor</span></p>
        <div class="phone" :class="{ closed: blocked('sms') }">
          <p class="from">Mağazan</p>
          <p class="bubble" data-test="sms">{{ onScreen.texts[0] }}<span v-if="caret === 'sms'" class="caret"></span></p>
        </div>
        <p v-if="blocked('sms')" class="blocked" data-test="blocked-sms">{{ blocked('sms') }}</p>
      </div>
      <div>
        <p class="channel">
          <i class="email"></i>E-posta<span v-if="caret === 'subject' || caret === 'email'">yazılıyor</span
          ><span v-else-if="waits('email')">SMS'ten sonra</span>
        </p>
        <div class="mail" :class="{ closed: blocked('email') }">
          <p class="subject" data-test="subject">{{ onScreen.texts[1] }}<span v-if="caret === 'subject'" class="caret"></span></p>
          <p class="letter" data-test="email">{{ onScreen.texts[2] }}<span v-if="caret === 'email'" class="caret"></span></p>
        </div>
        <p v-if="blocked('email')" class="blocked" data-test="blocked-email">{{ blocked('email') }}</p>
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
    <p class="quiet-note">Sağdaki bir noktayı seç, o kişiye gidecek mesajı gör.</p>
  </div>

  <div class="actions">
    <button type="button" class="second" @click="emit('go', 'kitle')">Kitleye dön</button>
    <p>{{ ready ? '' : 'Mesajlar bitince devam edebilirsin.' }}</p>
    <button type="button" class="main" :disabled="!ready" @click="emit('go', 'onay')">
      {{ sent ? 'Onaya geç' : 'Son kontrole geç' }}
    </button>
  </div>
</template>
