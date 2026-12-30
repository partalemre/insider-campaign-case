<script setup lang="ts">
import { computed, ref } from 'vue'
import { approveCampaign, type Campaign } from '../api'
import { count, nobodyReason, sharedNote, stopsNote } from '../campaign'
import { GETS_NOTHING } from '../crowd'
import { titleOf, type StepName } from '../steps'

// Step 4: the approval. One look says to whom, what, how many messages, and
// how many people get nothing and why. The one button starts the sending.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ go: [step: StepName]; approved: [campaign: Campaign] }>()

const audience = computed(() => props.campaign.audience!)
const rules = computed(() => props.campaign.rules.filter((rule) => rule.scope === 'audience'))
const sms = computed(() => props.campaign.texts.find((text) => text.channel === 'sms'))
const email = computed(() => props.campaign.texts.find((text) => text.channel === 'email'))
// Why this campaign cannot be approved; empty when it can: nobody to send
// to, or something in a text that the check found and nobody has settled.
const nobody = computed(() => nobodyReason(audience.value) || stopsNote(props.campaign.texts))
const sent = computed(() => props.campaign.sending !== null)

const approving = ref(false)
// What the server said when it refused the approval.
const refusal = ref('')

// The approval carries the version and the two numbers that are on the
// screen at the click. If any of them is no longer true the server sends
// nothing and says why; the stream brings the new numbers.
async function approve() {
  approving.value = true
  refusal.value = ''
  try {
    emit('approved', await approveCampaign(props.campaign.id, {
      version: props.campaign.version,
      sms: audience.value.sms,
      email: audience.value.email,
    }))
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  approving.value = false
}
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('onay', campaign, false) }}</h1>
    <p v-if="sent" class="sub">Gönderim başladı; istek ve mesajlar artık değişmez.</p>
    <p v-else-if="nobody" class="sub" data-test="nobody">{{ nobody }}</p>
    <p v-else class="sub">Bastığın anda gönderim başlar ve geri alınamaz.</p>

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
          <b><span data-test="recipients-sms">{{ count(audience.sms) }}</span> kişiye</b>
          <span class="serif final">{{ sms.body_named }}{{ sms.footer }}</span>
        </dd>
        <dd v-else data-test="no-sms">Bu kampanyada SMS yok.</dd>
      </div>
      <div>
        <dt>E-posta</dt>
        <dd v-if="email">
          <b><span data-test="recipients-email">{{ count(audience.email) }}</span> kişiye</b>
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
    </dl>
    <p v-if="refusal" class="problem" role="alert">{{ refusal }}</p>
  </div>

  <div class="actions">
    <button type="button" class="second" @click="emit('go', 'mesajlar')">Mesajlara dön</button>
    <p></p>
    <button v-if="sent" type="button" class="main" @click="emit('go', 'gonderim')">Gönderimi gör</button>
    <button v-else type="button" class="main" :disabled="approving || nobody !== ''" @click="approve">
      {{ count(audience.sms + audience.email) }} mesajı gönder
    </button>
  </div>
</template>
