<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { approveCampaign, unschedule, type Campaign, type Repeat } from '../api'
import { canSkip, droppedLines, droppedNote, goes, goesLine, mustChoose, repeatNote } from '../approval'
import { count, nobodyReason, sharedNote, stopsNote, timeOf } from '../campaign'
import { GETS_NOTHING } from '../crowd'
import { unsaved } from '../drafts'
import { momentMissing, sendLabel, startsLine, suggestLine, wallOf } from '../schedule'
import { titleOf, type StepName } from '../steps'

// Step 4: the approval. One look says to whom, what, how many messages, and
// how many people get nothing and why. The one button starts the sending.
//
// The people are those of the list that was frozen when the texts were
// ready: its numbers are what is approved, and nobody who is not on it gets
// a message. When people of the list already had the same message from
// another campaign the marketer chooses first, and nothing is chosen for them.
//
// The sending may also start at a later moment on Istanbul's clock. The
// campaign then waits here, and until its hour the approval can be taken back.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ go: [step: StepName]; approved: [campaign: Campaign | null]; changed: [campaign: Campaign | null] }>()

const audience = computed(() => props.campaign.audience!)
const list = computed(() => props.campaign.list)
const rules = computed(() => props.campaign.rules.filter((rule) => rule.scope === 'audience'))
const sms = computed(() => props.campaign.texts.find((text) => text.channel === 'sms'))
const email = computed(() => props.campaign.texts.find((text) => text.channel === 'email'))
const sent = computed(() => props.campaign.sending !== null)
// Approved for a later hour that has not come.
const waits = computed(() => props.campaign.status === 'scheduled')

// "Not to them" or "to them too"; nothing until the marketer chooses.
const choice = ref<Repeat>('')
// The present goes on while the step is open: a chosen moment may pass.
const now = ref(new Date())
const ticking = window.setInterval(() => (now.value = new Date()), 5000)
onUnmounted(() => window.clearInterval(ticking))
const repeats = computed(() => (sent.value || waits.value ? '' : repeatNote(list.value, now.value)))
// A choice that is no longer needed (the text was changed in another tab) is not sent.
const chosen = computed<Repeat>(() => (repeats.value ? choice.value : ''))
// The numbers on the screen, and in the approval: those of the list. A
// campaign from before there were lists has the numbers of its audience.
const on = computed(() => goes(list.value, '') ?? { sms: audience.value.sms, email: audience.value.email })
const going = computed(() => goes(list.value, chosen.value) ?? on.value)
// Why this campaign cannot be approved; empty when it can: nobody to send
// to, or something in a text that the check found and nobody has settled.
const nobody = computed(
  () =>
    nobodyReason(audience.value) ||
    stopsNote(props.campaign.texts) ||
    (unsaved(props.campaign.id).length > 0 ? 'Mesajlar adımında kaydetmediğin bir metin var: önce kaydet ya da vazgeç.' : '') ||
    (on.value.sms + on.value.email === 0 ? 'Listede mesaj gönderilebilecek kimse yok.' : ''),
)

// "Now" unless the marketer chooses otherwise, also when the brief names a
// moment: that one is only proposed.
const later = ref(false)
const at = ref('')
const missing = computed(() => (later.value ? momentMissing(at.value, now.value) : ''))
const suggestion = computed(() =>
  later.value && at.value === props.campaign.suggested?.at ? '' : suggestLine(props.campaign.suggested, now.value),
)
const field = useTemplateRef<HTMLInputElement>('field')
async function takeSuggestion() {
  later.value = true
  at.value = props.campaign.suggested!.at
  // The button that was pressed is gone.
  await nextTick()
  field.value?.focus()
}
// Back from the wait the approval starts anew, with nothing chosen.
watch(waits, (waiting) => {
  if (waiting) return
  later.value = false
  at.value = ''
  choice.value = ''
})

const approving = ref(false)
// What the server said when it refused the approval, or to take it back.
const refusal = ref('')

// The approval carries the version, the two numbers of the list and the
// choice that are on the screen at the click. If any of them is no longer
// true the server sends nothing and says why; the stream brings the new list.
async function approve() {
  approving.value = true
  refusal.value = ''
  const when = { later: later.value, at: later.value ? at.value : '' }
  try {
    const view = await approveCampaign(props.campaign.id, { version: props.campaign.version, ...on.value, repeat: chosen.value, ...when })
    if (when.later) await stay(view)
    else emit('approved', view)
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  approving.value = false
}

// Takes the approval back while the campaign waits for its hour.
async function takeBack() {
  approving.value = true
  refusal.value = ''
  try {
    await stay(await unschedule(props.campaign.id, props.campaign.version))
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  approving.value = false
}

// The campaign changed and this step stays open: its new heading takes the
// focus, for the button that was pressed is gone.
const heading = useTemplateRef<HTMLElement>('heading')
async function stay(view: Campaign | null) {
  emit('changed', view)
  await nextTick()
  heading.value?.focus({ preventScroll: true })
}
</script>

<template>
  <div class="inner">
    <h1 ref="heading" tabindex="-1">{{ titleOf('onay', campaign, false, now) }}</h1>
    <!-- The hour came and nothing was sent: why, in the server's words. -->
    <p v-if="campaign.status === 'ready' && campaign.error" class="problem" role="status" data-test="returned">{{ campaign.error }}</p>
    <p v-if="sent" class="sub">Gönderim başladı; istek ve mesajlar artık değişmez.</p>
    <p v-else-if="waits" class="sub" data-test="waits">
      O saatte izinler ve kurallar yeniden kontrol edilir; listeye kimse eklenmez. O ana kadar vazgeçebilirsin.
      {{ list?.choice === 'skip' ? 'Aynı mesajı daha önce alanlara gönderilmeyecek; bunu seçtin.' : '' }}
    </p>
    <p v-else-if="nobody" class="sub" data-test="nobody">{{ nobody }}</p>
    <p v-else class="sub">{{ startsLine(later, at, now) }}</p>
    <p v-if="sent && droppedNote(campaign)" class="sub" data-test="dropped">{{ droppedNote(campaign) }}</p>

    <dl class="summary">
      <div>
        <dt>Kime</dt>
        <dd>
          <b><span data-test="matching">{{ count(audience.matching) }}</span> kişi</b>
          <ul>
            <li v-for="rule in rules" :key="rule.reading">{{ rule.reading }}</li>
          </ul>
        </dd>
      </div>
      <div>
        <dt>SMS</dt>
        <dd v-if="sms">
          <b><span data-test="recipients-sms">{{ count(on.sms) }}</span> kişiye</b>
          <span class="serif final">{{ sms.body_named }}{{ sms.footer }}</span>
        </dd>
        <dd v-else data-test="no-sms">Bu kampanyada SMS yok.</dd>
      </div>
      <div>
        <dt>E-posta</dt>
        <dd v-if="email">
          <b><span data-test="recipients-email">{{ count(on.email) }}</span> kişiye</b>
          <span class="serif">{{ email.subject_named }}</span>
        </dd>
        <dd v-else data-test="no-email">Bu kampanyada e-posta yok.</dd>
      </div>
      <div>
        <dt>Gitmeyecek</dt>
        <dd>
          <b><span data-test="recipients-none">{{ count(audience.groups.neither) }}</span> kişi</b>
          <span>{{ GETS_NOTHING }}.</span>
          <span v-if="sharedNote(audience)" class="more" data-test="shared">{{ sharedNote(audience) }}</span>
        </dd>
      </div>
      <div v-if="list">
        <dt>Liste</dt>
        <dd>
          <span data-test="listed">{{ timeOf(list.at, now) }} itibarıyla. Onayladığında yalnız bu listedekilere gider; listeye kimse eklenmez.</span>
          <ul v-if="sent && list.dropped.length > 0" data-test="dropped-why">
            <li v-for="line in droppedLines(list.dropped)" :key="line">{{ line }}</li>
          </ul>
        </dd>
      </div>
    </dl>

    <!-- People who already had this message: the marketer chooses, and
         neither answer is chosen for them. -->
    <fieldset v-if="repeats && list" class="repeat" data-test="repeat">
      <legend>{{ repeats }}</legend>
      <label>
        <input v-model="choice" type="radio" name="repeat" value="skip" :disabled="approving || !canSkip(list)" />Onlara gönderme
      </label>
      <label><input v-model="choice" type="radio" name="repeat" value="send" :disabled="approving" />Yine de gönder</label>
      <p v-if="!canSkip(list)" class="quiet-note" data-test="all-had-it">
        Listedeki herkes bu mesajı almış: onlara göndermeyince kimse kalmıyor. Yine de gönderebilir ya da mesajlara dönüp metni
        değiştirebilirsin.
      </p>
    </fieldset>

    <!-- When: at once, unless the marketer chooses a later moment. -->
    <template v-if="!sent && !waits && !nobody">
      <fieldset class="whose" data-test="when">
        <legend>Ne zaman?</legend>
        <label><input v-model="later" type="radio" name="when" :value="false" :disabled="approving" />Şimdi gönder</label>
        <label><input v-model="later" type="radio" name="when" :value="true" :disabled="approving" />İleri bir saatte gönder</label>
      </fieldset>
      <p v-if="later" class="quiet-note">
        <label>
          Gönderim zamanı (İstanbul saatiyle)
          <input ref="field" v-model="at" type="datetime-local" :min="wallOf(now)" :disabled="approving" />
        </label>
      </p>
      <p v-if="suggestion" class="quiet-note" data-test="suggested">
        {{ suggestion }}
        <button type="button" class="second" :disabled="approving" @click="takeSuggestion">Bu saati seç</button>
      </p>
    </template>
    <p v-if="refusal" class="problem" role="alert">{{ refusal }}</p>
  </div>

  <div class="actions">
    <button v-if="!waits" type="button" class="second" @click="emit('go', 'mesajlar')">Mesajlara dön</button>
    <p data-test="goes">
      {{ sent || waits || nobody ? '' : mustChoose(list, chosen) ? 'Önce seç: daha önce alanlara gönderilsin mi?' : missing || goesLine(going) }}
    </p>
    <button v-if="sent" type="button" class="main" @click="emit('go', 'gonderim')">Gönderimi gör</button>
    <button v-else-if="waits" type="button" class="main" :disabled="approving" @click="takeBack">Vazgeç</button>
    <button
      v-else
      type="button"
      class="main"
      :disabled="approving || nobody !== '' || mustChoose(list, chosen) || missing !== ''"
      @click="approve"
    >
      {{ sendLabel(going.sms + going.email, later ? at : '', now) }}
    </button>
  </div>
</template>
