<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { getPersonTexts, type Campaign, type Channel, type Person, type PersonTexts } from '../api'
import { blockedLine } from '../campaign'
import { titleOf, type StepName } from '../steps'

// Step 3: what. The SMS as it looks on a phone and the e-mail as it looks in
// an inbox. While a text is being written it grows with every event of the
// stream. The body is shown as the server filled it in: for a recipient with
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
const blocked = (channel: Channel) =>
  shown.value && props.person ? blockedLine(props.person.first_name, channel, shown.value[channel].blocked) : ''
// The texts are written one after the other: this is the one being written now.
const beingWritten = computed(() => props.campaign.texts.find((one) => one.status === 'writing')?.channel)
const waits = (channel: Channel) => text(channel)?.status === 'writing' && beingWritten.value !== channel
const sent = computed(() => props.campaign.sending !== null)
const ready = computed(() => props.campaign.status === 'ready' || sent.value)
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('mesajlar', campaign, false) }}</h1>
    <p class="sub">
      {{ sent ? 'Gönderim başladı; mesajlar artık değişmez.' : 'Müşteri bu iki mesajı böyle görecek.' }}
    </p>

    <div class="texts">
      <div>
        <p class="channel"><i class="sms"></i>SMS<span v-if="beingWritten === 'sms'">yazılıyor</span></p>
        <div class="phone" :class="{ closed: blocked('sms') }">
          <p class="from">Mağazan</p>
          <p class="bubble" data-test="sms">{{ body('sms') }}<span v-if="beingWritten === 'sms'" class="caret"></span></p>
        </div>
        <p v-if="blocked('sms')" class="blocked" data-test="blocked-sms">{{ blocked('sms') }}</p>
      </div>
      <div>
        <p class="channel">
          <i class="email"></i>E-posta<span v-if="beingWritten === 'email'">yazılıyor</span
          ><span v-else-if="waits('email')">SMS'ten sonra</span>
        </p>
        <div class="mail" :class="{ closed: blocked('email') }">
          <p class="subject" data-test="subject">{{ email?.subject }}</p>
          <p class="letter" data-test="email">{{ body('email') }}<span v-if="beingWritten === 'email'" class="caret"></span></p>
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
