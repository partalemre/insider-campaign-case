<script setup lang="ts">
import { computed, nextTick, useTemplateRef, watch } from 'vue'
import type { Campaign, Claim } from './api'
import { saidWith } from './sources'

// The marketer's own words above the texts: the brief, and what they
// answered. The words that a lit claim of a text rests on are lit here. While
// one is lit this stays in view at the top, also when its text is further
// down; the pointer passes through it, so it never takes the pointer off the
// words it is about. Nothing here changes its height while a text is typed:
// the boxes below must not move.
const props = defineProps<{ campaign: Campaign; lit: Claim | null }>()
const said = computed(() => saidWith(props.campaign, props.lit))
// A long brief scrolls in its own box: the lit words are brought into it.
const box = useTemplateRef<HTMLElement>('box')
watch(
  () => props.lit,
  async () => {
    await nextTick()
    const mark = box.value?.querySelector('mark')
    if (box.value && mark) box.value.scrollTop = Math.max(0, mark.offsetTop - box.value.clientHeight / 2)
  },
)
</script>

<template>
  <section class="said-text" :class="{ on: lit }" data-test="yours" aria-label="İsteğin ve cevapların">
    <div ref="box" class="box">
      <p v-for="one in said" :key="one.answer"><small>{{ one.answer === 0 ? 'İsteğin' : 'Cevabın' }}</small
        ><template v-for="(piece, i) in one.pieces" :key="i"><mark v-if="piece.lit">{{ piece.text }}</mark
          ><template v-else>{{ piece.text }}</template></template></p>
    </div>
  </section>
  <p class="unmarked" data-test="unmarked">
    Altı çizili söz senin yazdığına dayanıyor; üstüne gel, dayandığı yer yansın. Altı çizili olmaması “doğru” demek
    değildir: gerisini sen oku.
  </p>
</template>

<style scoped>
.said-text{margin-top:20px;background:var(--ground);border-radius:12px}
/* The pane of the step has 44px of room above; what passes there is covered. */
.said-text.on{position:sticky;top:-36px;z-index:2;pointer-events:none;box-shadow:0 0 0 2px var(--pine)}
.box{position:relative;max-height:144px;overflow:auto;padding:12px 16px;font:16px/1.5 "Source Serif 4",serif}
.box p + p{margin-top:4px}
.box p{white-space:pre-wrap}
small{font:600 13px/1.5 "Public Sans",sans-serif;color:var(--soft);margin-right:8px}
mark{background:var(--pine);color:#fff;border-radius:3px}
@media (max-width:860px){.said-text.on{top:8px}}
.unmarked{margin-top:8px;font-size:14px;line-height:1.45;color:var(--soft)}
</style>
