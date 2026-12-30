<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Campaign, Channel } from '../api'
import type { StepName } from '../steps'

// Step 3: what. The SMS as it looks on a phone and the e-mail as it looks in
// an inbox. While a text is being written it grows with every event of the
// stream. The body is shown as the server filled it in, for a recipient with
// a name or for one with no name on record.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ go: [step: StepName] }>()

const named = ref(true)
const text = (channel: Channel) => props.campaign.texts.find((one) => one.channel === channel)
const sms = computed(() => text('sms'))
const email = computed(() => text('email'))
const body = (channel: Channel) => {
  const one = text(channel)
  return one ? (named.value ? one.body_named : one.body_nameless) : ''
}
const written = computed(() => props.campaign.texts.length > 0 && props.campaign.texts.every((one) => one.status === 'ready'))
const sent = computed(() => props.campaign.sending !== null)
const ready = computed(() => props.campaign.status === 'ready' || sent.value)
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ sent ? 'Giden mesajlar' : written ? 'Mesajları oku' : 'Mesajlar yazılıyor' }}</h1>
    <p class="sub">
      {{ sent ? 'Gönderim başladı; mesajlar artık değişmez.' : 'Müşteri bu iki mesajı böyle görecek.' }}
    </p>

    <div class="texts">
      <div>
        <p class="channel"><i class="sms"></i>SMS<span v-if="sms?.status === 'writing'">yazılıyor</span></p>
        <div class="phone">
          <p class="from">Mağazan</p>
          <p class="bubble" data-test="sms">{{ body('sms') }}<span v-if="sms?.status === 'writing'" class="caret"></span></p>
        </div>
      </div>
      <div>
        <p class="channel"><i class="email"></i>E-posta<span v-if="email?.status === 'writing'">yazılıyor</span></p>
        <div class="mail">
          <p class="subject" data-test="subject">{{ email?.subject }}</p>
          <p class="letter" data-test="email">{{ body('email') }}<span v-if="email?.status === 'writing'" class="caret"></span></p>
        </div>
      </div>
    </div>

    <fieldset class="whose">
      <legend>Kime böyle görünür?</legend>
      <label><input v-model="named" type="radio" name="whose" :value="true" />Adı kayıtlı biri</label>
      <label><input v-model="named" type="radio" name="whose" :value="false" />Adı kayıtlı olmayan biri</label>
    </fieldset>
  </div>

  <div class="actions">
    <button type="button" class="second" @click="emit('go', 'kitle')">Kitleye dön</button>
    <p>{{ ready ? '' : 'Mesajlar bitince devam edebilirsin.' }}</p>
    <button type="button" class="main" :disabled="!ready" @click="emit('go', 'onay')">
      {{ sent ? 'Onaya geç' : 'Son kontrole geç' }}
    </button>
  </div>
</template>
