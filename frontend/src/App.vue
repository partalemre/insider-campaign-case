<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ASK_AGAIN_AFTER_MS, askReadiness, readinessText, type Readiness } from './readiness'

// Starts as "checking": the page claims nothing before the first answer.
const readiness = ref<Readiness>('checking')

// Asks, shows the answer, then asks again after a pause. The next question
// starts only after the previous answer, so requests never pile up.
async function keepAsking() {
  readiness.value = await askReadiness()
  window.setTimeout(keepAsking, ASK_AGAIN_AFTER_MS)
}

onMounted(keepAsking)
</script>

<template>
  <main>
    <h1>Smart Campaign Composer</h1>
    <p role="status" :data-readiness="readiness">{{ readinessText[readiness] }}</p>
  </main>
</template>

<style>
body {
  margin: 0;
  font-family: system-ui, sans-serif;
  color: #1f2328;
  background: #fafaf8;
}

main {
  max-width: 40rem;
  margin: 0 auto;
  padding: 4rem 1.5rem;
}

h1 {
  font-size: 1.5rem;
  font-weight: 600;
  margin: 0 0 0.75rem;
}

p {
  margin: 0;
  color: #57606a;
}
</style>
