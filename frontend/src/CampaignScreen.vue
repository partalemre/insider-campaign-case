<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { approveCampaign, eventsPath, getCampaign, type Campaign } from './api'
import BriefText from './BriefText.vue'
import { useBond } from './bond'
import {
  CHANNELS,
  channelName,
  count,
  matchingTail,
  nobodyReason,
  rowsOf,
  SENDING_STATES,
  sendingStateLabel,
  sendingWarning,
  sentShare,
  stepsOf,
  whatLine,
  whoLine,
  writingLead,
} from './campaign'
import MessageBox from './MessageBox.vue'
import RuleRows from './RuleRows.vue'

const props = defineProps<{ id: number }>()

const campaign = ref<Campaign | null>(null)
// Why the campaign could not be opened, in the server's words.
const problem = ref('')

// The work runs on the server; this screen only watches. Every event is the
// whole view again, so the screen just replaces what it shows, and the
// browser reconnects the stream by itself. The view is also asked for once:
// a stream cannot say "there is no such campaign", and an answer that comes
// after the first event must not put an older view back.
const events = new EventSource(eventsPath(props.id))
events.addEventListener('campaign', (event) => {
  campaign.value = JSON.parse(event.data)
})
getCampaign(props.id).then(
  (first) => (campaign.value ??= first),
  (reason: Error) => (problem.value = reason.message),
)
onUnmounted(() => events.close())

const bond = useBond(() => campaign.value?.parts ?? [])
const who = computed(() => (campaign.value ? rowsOf(campaign.value, 'audience') : []))
const what = computed(() => (campaign.value ? rowsOf(campaign.value, 'message') : []))
const audienceRules = computed(() => campaign.value?.rules.filter((rule) => rule.scope === 'audience').length ?? 0)

// In the template: the dark block says the one thing the marketer must do or
// know right now. On the right the order never changes, who and then what;
// once sending has begun the status table comes first and shares the first
// column with "who". Before the campaign has arrived, or when it cannot be
// opened, the same two panes are there, so the page does not jump.

// Why this campaign cannot be approved; empty when it can.
const nobody = computed(() => (campaign.value?.audience ? nobodyReason(campaign.value.audience) : ''))

const approving = ref(false)
// What the server said when it refused the approval.
const refusal = ref('')

// The approval carries the version and the two numbers that are on the
// screen at the click. If any of them is no longer true the server sends
// nothing and says why; the stream brings the new numbers.
async function approve(seen: Campaign) {
  if (!seen.audience) return
  approving.value = true
  refusal.value = ''
  try {
    const approved = await approveCampaign(seen.id, {
      version: seen.version,
      sms: seen.audience.sms,
      email: seen.audience.email,
    })
    // The stream may already have brought something newer than this answer.
    if (campaign.value?.status === 'ready') campaign.value = approved
  } catch (reason) {
    refusal.value = (reason as Error).message
  }
  approving.value = false
}
</script>

<template>
  <div
    v-if="campaign"
    class="cols"
    :class="{ 'approve-last': campaign.status === 'ready' }"
    :data-status="campaign.status"
  >
    <aside class="left">
      <div class="asked">
        <BriefText :plan="campaign" :bond="bond" />
        <p v-if="campaign.sending" class="under-brief">Gönderim başladı; istek ve mesajlar artık değişmez.</p>
      </div>

      <div class="now-wrap">
        <div class="now">
          <template v-if="campaign.status === 'understanding'">
            <h2>İstek okunuyor</h2>
            <p class="lead">Sistem isteğinden kimi ve neyi anladığını çıkarıyor.</p>
          </template>
          <template v-else-if="campaign.status === 'asking'">
            <h2>Devam etmeden bir soru</h2>
            <p v-for="(question, i) in campaign.questions" :key="i" class="lead">{{ question }}</p>
            <p>
              Bu adımda soruya ekrandan cevap verilemiyor. İsteği daha açık yazıp yeni bir kampanya başlat.
            </p>
          </template>
          <template v-else-if="campaign.status === 'writing'">
            <h2>Mesajlar yazılıyor</h2>
            <p class="lead">{{ writingLead(campaign.texts) }}</p>
            <p v-if="campaign.audience">
              {{ count(campaign.audience.matching) }} kişi kurala uyuyor. Mesajlar bitince kaç kişiye ne gideceği
              burada yazacak.
            </p>
          </template>
          <template v-else-if="campaign.status === 'ready'">
            <h2>{{ nobody ? 'Onaylanamıyor' : 'Onayını bekliyor' }}</h2>
            <p v-if="campaign.audience" class="lead">
              {{ count(campaign.audience.sms) }} kişiye SMS, {{ count(campaign.audience.email) }} kişiye
              <span class="nb">e-posta</span> gidecek.
            </p>
            <p v-if="nobody" data-test="nobody">{{ nobody }}</p>
            <p v-else>Onaylayınca gönderim başlar ve geri alınamaz.</p>
            <button
              type="button"
              class="go"
              :disabled="approving || !campaign.audience || nobody !== ''"
              @click="approve(campaign)"
            >
              Onayla ve gönder
            </button>
            <p v-if="refusal" class="warn" role="alert">{{ refusal }}</p>
          </template>
          <template v-else-if="campaign.status === 'failed'">
            <h2>Hazırlanamadı</h2>
            <p class="lead">{{ campaign.error }}</p>
          </template>
          <template v-else>
            <h2>{{ campaign.status === 'done' ? 'Tamamlandı' : 'Gönderiliyor' }}</h2>
            <p v-if="campaign.status === 'done'" class="lead">Gönderim tamamlandı.</p>
            <template v-if="campaign.sending">
              <div v-for="channel in CHANNELS" :key="channel" class="lane">
                <div class="top">
                  <span class="name">{{ channelName[channel] }}</span>
                  <span class="sent">
                    {{ count(campaign.sending[channel].sent) }}
                    <small>/ {{ count(campaign.sending[channel].total) }} gönderildi</small>
                  </span>
                </div>
                <div class="bar-line"><i :style="{ width: `${sentShare(campaign.sending[channel])}%` }"></i></div>
              </div>
              <p v-if="sendingWarning(campaign.sending)" class="warn">{{ sendingWarning(campaign.sending) }}</p>
            </template>
            <p>
              “Gönderildi”, gönderim servisi mesajı kabul etti demek. Telefona ya da gelen kutusuna ulaştığı
              bilinmiyor.
            </p>
            <p v-if="campaign.status === 'done'">
              <a href="/ledger" target="_blank" rel="noopener">Gönderim servisinin kayıt defteri</a>
            </p>
          </template>
        </div>
      </div>

      <div class="steps-wrap">
        <ol class="steps" aria-label="Adımlar">
          <li v-for="step in stepsOf(campaign)" :key="step.name" :aria-current="step.current ? 'step' : undefined">
            {{ step.name }} <span>{{ step.state }}</span>
          </li>
        </ol>
      </div>
    </aside>

    <main class="right">
      <section v-if="campaign.sending">
        <h2>Gönderim</h2>
        <table>
          <thead>
            <tr>
              <th scope="col">Durum</th>
              <th v-for="channel in CHANNELS" :key="channel" scope="col">{{ channelName[channel] }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="state in SENDING_STATES" :key="state" :class="{ sum: state === 'total' }">
              <td>{{ sendingStateLabel[state] }}</td>
              <td v-for="channel in CHANNELS" :key="channel" :data-test="`count-${state}-${channel}`">{{ count(campaign.sending[channel][state]) }}</td>
            </tr>
          </tbody>
        </table>
      </section>

      <section>
        <h2>Kime gidecek</h2>
        <p v-if="whoLine(campaign)" class="sub">{{ whoLine(campaign) }}</p>
        <RuleRows v-if="who.length > 0" :rows="who" :bond="bond" />
        <template v-if="campaign.audience">
          <p class="total">
            <span data-test="matching">{{ count(campaign.audience.matching) }}</span> kişi
            {{ matchingTail(audienceRules) }}
          </p>
          <p class="note">
            Mesaj alacaklar: SMS izni olan
            <span data-test="recipients-sms">{{ count(campaign.audience.sms) }}</span> kişi, e-posta izni olan
            <span data-test="recipients-email">{{ count(campaign.audience.email) }}</span> kişi. İzni olmayana o
            kanaldan gönderilmez.
          </p>
        </template>
      </section>

      <section>
        <h2>Ne gidecek</h2>
        <p v-if="whatLine(campaign)" class="sub">{{ whatLine(campaign) }}</p>
        <RuleRows v-if="what.length > 0" :rows="what" :bond="bond" />
        <MessageBox v-for="text in campaign.texts" :key="text.id" :text="text" />
      </section>
    </main>
  </div>

  <div v-else class="cols">
    <aside class="left">
      <div v-if="problem" class="now-wrap">
        <div class="now">
          <h2>Kampanya açılamadı</h2>
          <p class="lead">{{ problem }}</p>
        </div>
      </div>
    </aside>
    <main class="right"></main>
  </div>
</template>
