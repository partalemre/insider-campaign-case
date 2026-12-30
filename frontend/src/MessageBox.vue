<script setup lang="ts">
import { computed, ref } from 'vue'
import type { MessageText } from './api'
import { channelName, NAME_PLACE, SAMPLE_NAME, withSampleName } from './campaign'

// One text that goes to customers: the SMS as a bubble, the e-mail as a box
// with its subject. While it is being written it grows with every event.
const props = defineProps<{ text: MessageText }>()

// The text is shown with a sample name; the marketer can ask to see the
// place of the name itself. Nothing is offered while the text is still
// growing, and there is no control that does nothing: editing and the
// character counter are not built yet.
const raw = ref(false)
const shown = (text: string) => (raw.value ? text : withSampleName(text))

const writing = computed(() => props.text.status === 'writing')
const paragraphs = computed(() => shown(props.text.body).split(/\n{2,}/))
const hasName = computed(() => (props.text.subject + props.text.body).includes(NAME_PLACE))
</script>

<template>
  <div class="msg">
    <h3>
      {{ channelName[text.channel] }}
      <span v-if="writing" class="writing">yazılıyor</span>
    </h3>
    <p v-if="text.channel === 'sms'" class="sms">{{ shown(text.body) }}<span v-if="writing" class="caret"></span></p>
    <div v-else class="mail">
      <p v-if="text.subject" class="subj">{{ shown(text.subject) }}</p>
      <div class="body">
        <p v-for="(paragraph, i) in paragraphs" :key="i">{{ paragraph }}<span v-if="writing && i === paragraphs.length - 1" class="caret"></span></p>
      </div>
    </div>
    <div v-if="!writing" class="acts">
      <span v-if="!raw">{{ SAMPLE_NAME }}'ye böyle görünecek</span>
      <button v-if="hasName" type="button" class="link" @click="raw = !raw">
        {{ raw ? 'Adla göster' : 'Ad yerini göster' }}
      </button>
    </div>
  </div>
</template>
