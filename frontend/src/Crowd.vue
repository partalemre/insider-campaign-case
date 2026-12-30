<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import { cardText, dotAt, gridOf, moveTo, spotOf, type Card, type Fill, type Grid, type Scene } from './crowd'
import { still } from './motion'

// Draws the dots of a scene on a canvas and lets one be chosen, with the
// pointer or with the arrow keys. Which dots, in what order and how they are
// painted is decided in crowd.ts; this component only moves them there.
//
// A dot moves only when its place or its paint changed, and not at all when
// the person asked for less motion. Everything the dots say is also written
// beside them by the parent; the chosen person is read out from here.
const props = defineProps<{
  scene: Scene
  // How many people there are; `scene.paint` has one entry for each.
  people: number
  card: (person: number) => Card
}>()

const MINT = '#A9E5CF'
const RING = '#9DBDB2'
const colour: Record<'sms' | 'email' | 'bad', string> = { sms: '#FFC145', email: '#8EC5FF', bad: '#FF8A5B' }
// How strongly a half is filled while its message still waits.
const WAITING = 0.2

// One dot: where it is and how it looks now, and where it is going.
interface Dot {
  x: number
  y: number
  r: number
  a: number
  s: number
  e: number
  to: { x: number; y: number; r: number; a: number; s: number; e: number }
}

const box = useTemplateRef<HTMLDivElement>('box')
const canvas = useTemplateRef<HTMLCanvasElement>('canvas')
const cardBox = useTemplateRef<HTMLDivElement>('cardBox')
const dots: Dot[] = []
let grid: Grid = { cell: 0, cols: 1 }
let width = 0
let height = 0
let placed = false
let moving = false

// The chosen person: their place in `people`, -1 for nobody. A click or a
// key pins the card; a pointer that only passes over does not.
const chosen = ref(-1)
const pinned = ref(false)
const shown = ref<Card | null>(null)
const cardAt = ref({ left: '0px', top: '0px' })
// What a screen reader hears when a person is chosen.
const spoken = ref('')

const strength = (fill: Fill | null) => (fill === null ? 0 : fill === 'dim' ? WAITING : 1)

// Gives every dot its target. The first time, and whenever motion is not
// wanted, the dots are put there at once.
function lay() {
  const { list, paint } = props.scene
  while (dots.length < props.people) dots.push({ x: 0, y: 0, r: 0, a: 0, s: 0, e: 0, to: { x: 0, y: 0, r: 0, a: 0, s: 0, e: 0 } })
  if (!width || !height) return
  grid = gridOf(list.length, width, height)
  const drawn = new Uint8Array(props.people)
  list.forEach((person, nth) => {
    Object.assign(dots[person]!.to, spotOf(nth, grid))
    drawn[person] = 1
  })
  dots.forEach((dot, person) => {
    const look = paint[person]
    dot.to.a = !drawn[person] || !look ? 0 : look.kind === 'plain' ? look.alpha : 1
    dot.to.s = look?.kind === 'channels' ? strength(look.sms) : 0
    dot.to.e = look?.kind === 'channels' ? strength(look.email) : 0
  })
  if (!placed) for (const dot of dots) Object.assign(dot, { x: dot.to.x, y: dot.to.y, r: dot.to.r })
  placed = true
  if (!moving) {
    moving = true
    requestAnimationFrame(frame)
  }
}

function frame() {
  const ctx = canvas.value?.getContext('2d')
  if (!ctx) return void (moving = false)
  const ease = still.value ? 1 : 0.13
  let unsettled = false
  ctx.clearRect(0, 0, width, height)
  dots.forEach((dot, person) => {
    for (const key of ['x', 'y', 'r', 'a', 's', 'e'] as const) {
      const gap = dot.to[key] - dot[key]
      if (Math.abs(gap) < 0.01) dot[key] = dot.to[key]
      else {
        dot[key] += gap * ease
        unsettled = true
      }
    }
    const look = props.scene.paint[person]
    if (dot.a < 0.02 || !look) return
    const arc = (from: number, to: number, radius = dot.r) => {
      ctx.beginPath()
      ctx.arc(dot.x, dot.y, radius, from, to)
    }
    if (look.kind === 'plain') {
      ctx.globalAlpha = dot.a
      ctx.fillStyle = MINT
      arc(0, 7)
      ctx.fill()
    } else if (look.kind === 'hollow') {
      ctx.globalAlpha = dot.a * 0.8
      ctx.strokeStyle = RING
      ctx.lineWidth = 1.2
      arc(0, 7, dot.r * 0.8)
      ctx.stroke()
    } else {
      // Two channels share the dot: the SMS takes the left half, the e-mail the right.
      const both = look.sms !== null && look.email !== null
      if (look.sms) {
        ctx.globalAlpha = dot.a * dot.s
        ctx.fillStyle = colour[look.sms === 'bad' ? 'bad' : 'sms']
        both ? arc(Math.PI / 2, Math.PI * 1.5) : arc(0, 7)
        ctx.fill()
      }
      if (look.email) {
        ctx.globalAlpha = dot.a * dot.e
        ctx.fillStyle = colour[look.email === 'bad' ? 'bad' : 'email']
        both ? arc(-Math.PI / 2, Math.PI / 2) : arc(0, 7)
        ctx.fill()
      }
    }
  })
  ctx.globalAlpha = 1
  const ringed = dots[chosen.value]
  if (ringed) {
    ctx.strokeStyle = '#fff'
    ctx.lineWidth = 2.5
    ctx.beginPath()
    ctx.arc(ringed.x, ringed.y, ringed.r + 4, 0, 7)
    ctx.stroke()
  }
  if (unsettled) requestAnimationFrame(frame)
  else moving = false
}

function redraw() {
  if (moving) return
  moving = true
  requestAnimationFrame(frame)
}

async function open(person: number, pin: boolean) {
  chosen.value = person
  pinned.value = pin
  shown.value = props.card(person)
  if (pin) spoken.value = cardText(shown.value)
  redraw()
  await nextTick()
  // Beside the dot, on the side that has room, and never outside the pane.
  const card = cardBox.value
  const to = dots[person]?.to
  if (!card || !to) return
  const w = card.offsetWidth
  const h = card.offsetHeight
  const left = to.x + 16 + w > width ? to.x - w - 16 : to.x + 16
  cardAt.value = {
    left: `${Math.max(0, Math.min(width - w, left))}px`,
    // A card taller than the dots (on a phone) grows upwards, over the number.
    top: `${Math.max(Math.min(0, height - h), Math.min(height - h, to.y - h / 2))}px`,
  }
}

function close() {
  if (chosen.value < 0) return
  chosen.value = -1
  pinned.value = false
  shown.value = null
  spoken.value = ''
  redraw()
}

// The person whose dot is under the pointer; -1 for none, or for a dot that is not drawn.
function under(event: MouseEvent): number {
  const edge = canvas.value!.getBoundingClientRect()
  const nth = dotAt(event.clientX - edge.left, event.clientY - edge.top, props.scene.list.length, grid)
  return nth < 0 ? -1 : props.scene.list[nth]!
}

function onMove(event: PointerEvent) {
  if (pinned.value || event.pointerType === 'touch') return
  const person = under(event)
  if (person < 0) close()
  else if (person !== chosen.value) open(person, false)
}

function onClick(event: MouseEvent) {
  const person = under(event)
  if (person < 0 || (pinned.value && person === chosen.value)) close()
  else open(person, true)
}

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape') return close()
  const { list } = props.scene
  const nth = moveTo(event.key, list.indexOf(chosen.value), list.length, grid.cols)
  if (nth === null) return
  event.preventDefault()
  open(list[nth]!, true)
}

// A new scene moves the dots. The chosen person stays chosen while their dot
// is still drawn, and their card says what is true now.
watch(
  () => props.scene,
  (scene) => {
    lay()
    if (chosen.value < 0) return
    if (scene.list.includes(chosen.value)) open(chosen.value, pinned.value)
    else close()
  },
)

let sizes: ResizeObserver | undefined
onMounted(() => {
  sizes = new ResizeObserver(() => {
    const edge = box.value!.getBoundingClientRect()
    if (edge.width === width && edge.height === height) return
    width = edge.width
    height = edge.height
    const ratio = window.devicePixelRatio || 1
    canvas.value!.width = width * ratio
    canvas.value!.height = height * ratio
    canvas.value!.getContext('2d')!.setTransform(ratio, 0, 0, ratio, 0, 0)
    // A new size is a new place for every dot, not a journey.
    placed = false
    lay()
    if (chosen.value >= 0) open(chosen.value, pinned.value)
  })
  sizes.observe(box.value!)
})
onUnmounted(() => sizes?.disconnect())
</script>

<template>
  <div
    ref="box"
    class="dots"
    tabindex="0"
    role="application"
    aria-label="Müşteri noktaları. Ok tuşlarıyla gez, Home ve End ile ilk ve son noktaya git, Escape ile kapat."
    data-test="dots"
    :data-dots="scene.list.length"
    @pointermove="onMove"
    @pointerleave="pinned || close()"
    @click="onClick"
    @keydown="onKey"
    @blur="close"
  >
    <canvas ref="canvas" aria-hidden="true"></canvas>
    <div v-if="shown" ref="cardBox" class="card" :style="cardAt" data-test="card">
      <b>{{ shown.name }}</b>
      <span class="who">{{ shown.who }}</span>
      <dl>
        <template v-for="[what, value] in shown.facts" :key="what">
          <dt>{{ what }}</dt>
          <dd>{{ value }}</dd>
        </template>
      </dl>
      <p v-if="shown.verdict" class="verdict">{{ shown.verdict }}</p>
    </div>
    <p class="hidden" aria-live="polite">{{ spoken }}</p>
  </div>
</template>
