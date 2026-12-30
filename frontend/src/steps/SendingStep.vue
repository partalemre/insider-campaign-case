<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign } from '../api'
import { droppedLines, droppedNote } from '../approval'
import { CHANNELS, channelName, count, laneNote, sentShare } from '../campaign'
import { titleOf } from '../steps'

// Step 5: the sending. One lane per channel: how many messages the sending
// service has accepted, and under it every other state that is not empty,
// by its fixed name (decision 17). The numbers of a lane add up to its total.
const props = defineProps<{ campaign: Campaign }>()
const emit = defineEmits<{ fresh: [] }>()

const done = computed(() => props.campaign.status === 'done')
const unknown = computed(() => CHANNELS.some((channel) => (props.campaign.sending?.[channel].unknown ?? 0) > 0))
</script>

<template>
  <div class="inner">
    <h1 tabindex="-1">{{ titleOf('gonderim', campaign, false) }}</h1>
    <p class="sub">
      {{
        done
          ? '“Gönderildi”, gönderim servisi mesajı kabul etti demek. Telefona ya da gelen kutusuna ulaşıp ulaşmadığını bilemeyiz.'
          : 'Sayfayı kapatsan da sürer.'
      }}
    </p>

    <div v-if="campaign.sending" class="lanes">
      <div v-for="channel in CHANNELS" :key="channel" class="lane">
        <p class="top">
          <b>{{ channelName[channel] }}</b>
          <span>
            <b :data-test="`count-sent-${channel}`">{{ count(campaign.sending[channel].sent) }}</b> /
            <span :data-test="`count-total-${channel}`">{{ count(campaign.sending[channel].total) }}</span> gönderildi
          </span>
        </p>
        <div class="track"><i :class="channel" :style="{ width: `${sentShare(campaign.sending[channel])}%` }"></i></div>
        <p class="note" :data-test="`lane-note-${channel}`">{{ laneNote(campaign.sending[channel]) }}</p>
      </div>
    </div>
    <!-- The people of the approved list who got no message after all, and why. -->
    <div v-if="campaign.list && campaign.list.dropped.length > 0" class="quiet-note" data-test="dropped">
      <p>{{ droppedNote(campaign) }}</p>
      <ul>
        <li v-for="line in droppedLines(campaign.list.dropped)" :key="line">{{ line }}</li>
      </ul>
    </div>
    <p v-if="unknown" class="quiet-note">
      Sonucu bilinmeyen mesaj yeniden gönderilmez: aynı kişiye iki kez gitmesin.
    </p>
  </div>

  <div class="actions">
    <p></p>
    <a class="second" href="/ledger" target="_blank" rel="noopener">Gönderim servisinin kayıt defteri</a>
    <button type="button" class="main" @click="emit('fresh')">Yeni kampanya</button>
  </div>
</template>
