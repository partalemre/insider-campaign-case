<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { changeText, getPersonTexts, type Campaign, type Channel, type Edit, type Person, type PersonTexts } from '../api'
import { rateOf, sharedStart, typedOf, typedOn } from '../arrive'
import { blockedLine, stopsNote } from '../campaign'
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
const emit = defineEmits<{ go: [step: StepName]; release: []; changed: [campaign: Campaign] }>()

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
let last = 0
function type(now: number) {
  frame = 0
  if (typed.value === null) return
  if (still.value) return void (typed.value = null)
  rate = rateOf(rate, arrived.value - typed.value)
  // The whole time since the last frame, however late this one is: on a
  // machine that is held up the letters come in larger steps, and the text
  // still is not behind what has arrived.
  typed.value = typedOn(typed.value, arrived.value, rate, now - last)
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

// --- What the check found, and the marketer's own hand ---

// A text can be changed, and a finding accepted, while the campaign waits
// for approval and nothing is being typed. The server checks and decides;
// this only sends what the marketer did and shows what came back.
const canChange = computed(() => props.campaign.status === 'ready' && typed.value === null)
const editing = ref<Channel | null>(null)
const draft = ref({ subject: '', body: '' })
const saving = ref(false)
// What the server said when it did not store a text.
const refusal = ref('')
function edit(channel: Channel) {
  const one = text(channel)
  if (!one) return
  draft.value = { subject: one.subject, body: one.body }
  editing.value = channel
  refusal.value = ''
}
async function change(channel: Channel, what: Partial<Edit>) {
  saving.value = true
  refusal.value = ''
  try {
    emit('changed', await changeText(props.campaign.id, channel, { version: props.campaign.version, subject: '', body: '', accept: null, ...what }))
    editing.value = null
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  saving.value = false
}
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
          : sms && email
            ? 'Müşteri bu iki mesajı böyle görecek.'
            : `Bu kampanya yalnız ${sms ? 'SMS' : 'e-posta'} ile gidiyor; öbür kanal hazırlanmadı.`
      }}
    </p>

    <div class="texts" :class="{ one: !sms || !email }">
      <div v-if="sms">
        <p class="channel"><i class="sms"></i>SMS<span v-if="caret === 'sms'">yazılıyor</span></p>
        <div class="phone" :class="{ closed: blocked('sms') }">
          <p class="from">Mağazan</p>
          <div class="bubble">
            <p data-test="sms">{{ onScreen.texts[0] }}<span v-if="caret === 'sms'" class="caret"></span></p>
            <!-- The way out: code adds it to every message, nobody writes it. -->
            <p v-if="footer('sms')" class="way-out" data-test="sms-footer">{{ footer('sms') }}</p>
          </div>
        </div>
        <p v-if="blocked('sms')" class="blocked" data-test="blocked-sms">{{ blocked('sms') }}</p>
      </div>
      <div v-if="email">
        <p class="channel">
          <i class="email"></i>E-posta<span v-if="caret === 'subject' || caret === 'email'">yazılıyor</span
          ><span v-else-if="waits('email')">SMS'ten sonra</span>
        </p>
        <div class="mail" :class="{ closed: blocked('email') }">
          <p class="subject" data-test="subject">{{ onScreen.texts[1] }}<span v-if="caret === 'subject'" class="caret"></span></p>
          <p class="letter" data-test="email">{{ onScreen.texts[2] }}<span v-if="caret === 'email'" class="caret"></span></p>
          <p v-if="footer('email')" class="way-out" data-test="email-footer">{{ footer('email') }}</p>
        </div>
        <p v-if="blocked('email')" class="blocked" data-test="blocked-email">{{ blocked('email') }}</p>
      </div>
    </div>

    <!-- What the check found, text by text, and the marketer's own hand. -->
    <template v-for="one in campaign.texts" :key="one.channel">
      <section v-if="findings(one.channel).length > 0 || (canChange && !sent)" class="checked" :data-test="`checked-${one.channel}`">
        <h2>{{ one.channel === 'sms' ? 'SMS' : 'E-posta' }}<small v-if="one.edited">sen yazdın</small></h2>
        <ul v-if="findings(one.channel).length > 0" class="findings">
          <li v-for="found in findings(one.channel)" :key="found.code + found.phrase" :class="{ stops: found.stops, hard: found.hard }">
            <span>{{ found.text }}</span>
            <button
              v-if="found.stops && !found.hard"
              type="button"
              :disabled="saving || !canChange"
              @click="change(one.channel, { accept: { code: found.code, phrase: found.phrase } })"
            >
              Kabul et
            </button>
            <b v-else-if="found.hard">Düzeltilmeden gönderilemez</b>
            <b v-else-if="found.accepted">Kabul ettin</b>
            <b v-else>Sen yazdın; yalnız hatırlatma</b>
          </li>
        </ul>
        <form v-if="editing === one.channel" class="rewrite" @submit.prevent="change(one.channel, draft)">
          <input v-if="one.channel === 'email'" v-model="draft.subject" aria-label="E-postanın konusu" maxlength="200" :disabled="saving" />
          <textarea
            v-model="draft.body"
            :aria-label="one.channel === 'sms' ? 'SMS metni' : 'E-postanın metni'"
            rows="4"
            maxlength="3000"
            :disabled="saving"
          ></textarea>
          <p class="quiet-note">
            Ad için başa <code v-pre>{{first_name}}</code> yaz; yalnız bir kez. Ret satırını sistem ekler. Bağlantı ve telefon
            yazılamaz.
          </p>
          <p v-if="refusal" class="problem" role="alert" data-test="refused">{{ refusal }}</p>
          <div>
            <button type="submit" class="save" :disabled="saving || draft.body.trim() === ''">Kaydet</button>
            <button type="button" :disabled="saving" @click="editing = null">Vazgeç</button>
          </div>
        </form>
        <button v-else-if="canChange && !sent" type="button" class="pen" @click="edit(one.channel)">Metni düzenle</button>
        <p v-if="refusal && editing !== one.channel && editing === null" class="problem" role="alert">{{ refusal }}</p>
      </section>
    </template>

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
    <p data-test="stops">{{ ready ? (sent ? '' : stopsNote(campaign.texts)) : 'Mesajlar bitince devam edebilirsin.' }}</p>
    <button type="button" class="main" :disabled="!ready" @click="emit('go', 'onay')">
      {{ sent ? 'Onaya geç' : 'Son kontrole geç' }}
    </button>
  </div>
</template>
