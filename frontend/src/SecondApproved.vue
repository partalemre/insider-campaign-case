<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign, Channel } from './api'
import { halvesLine, NO_WINNER } from './second'

// On the approval step, under the first text of a channel: how the people
// are split, and the second text as it goes out.
const props = defineProps<{ campaign: Campaign; channel: Channel }>()
const text = computed(() => props.campaign.second?.texts.find((one) => one.channel === props.channel))
</script>

<template>
  <template v-if="campaign.second && text">
    <span class="more" :data-test="`halves-${channel}`">{{ halvesLine(campaign, channel) }} Yukarıdaki A, aşağıdaki B.<template v-if="campaign.sending"> {{ NO_WINNER }}</template></span>
    <span class="serif final" :data-test="`second-${channel}`">{{ channel === 'sms' ? text.body_named + text.footer : text.subject_named }}</span>
  </template>
</template>
