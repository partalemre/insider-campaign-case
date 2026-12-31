<script setup lang="ts">
import { computed, nextTick, useTemplateRef } from 'vue'
import type { Suggested } from '../api'
import { suggestLine, wallOf } from '../schedule'

// When the sending starts: at once, or at a later moment on Istanbul's clock.
// The approval step shows it in one of two places: below the summary, with
// "now" chosen, as long as the brief names no moment; right under the
// heading, with nothing chosen, when it does. Somebody who wrote "yarın
// sabah" into the brief must not send at once by not scrolling.
defineProps<{ suggested: Suggested | null; now: Date; disabled: boolean }>()
// Null while the marketer has to choose and has not.
const later = defineModel<boolean | null>('later', { required: true })
const at = defineModel<string>('at', { required: true })

const field = useTemplateRef<HTMLInputElement>('field')
const suggestion = (suggested: Suggested | null, now: Date) => (later.value && at.value === suggested?.at ? '' : suggestLine(suggested, now))
const shown = computed(() => later.value === true)
async function take(suggested: Suggested) {
  later.value = true
  at.value = suggested.at
  // The button that was pressed is gone.
  await nextTick()
  field.value?.focus()
}
</script>

<template>
  <fieldset class="whose" data-test="when">
    <legend>Ne zaman?</legend>
    <label><input v-model="later" type="radio" name="when" :value="false" :disabled="disabled" />Şimdi gönder</label>
    <label><input v-model="later" type="radio" name="when" :value="true" :disabled="disabled" />İleri bir saatte gönder</label>
  </fieldset>
  <p v-if="shown" class="quiet-note">
    <label>
      Gönderim zamanı (İstanbul saatiyle)
      <input ref="field" v-model="at" type="datetime-local" :min="wallOf(now)" :disabled="disabled" />
    </label>
  </p>
  <p v-if="suggestion(suggested, now)" class="quiet-note" data-test="suggested">
    {{ suggestion(suggested, now) }}
    <button type="button" class="second" :disabled="disabled" @click="take(suggested!)">Bu saati seç</button>
  </p>
</template>
