<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import {
  bleedFor,
  dotAt,
  gridOf,
  inCanvas,
  LENS_RADIUS,
  moveTo,
  powerFor,
  RING,
  spotOf,
  tagSpot,
  throughLens,
  type Fill,
  type Grid,
  type Scene,
} from './crowd'
import { still } from './motion'

// Draws the dots of a scene on a canvas and lets one be chosen, with the
// pointer, a finger or the arrow keys. Which dots, in what order and how they
// are painted, and how the lens bends them, is decided in crowd.ts; this
// component only moves them there.
//
// The neighbourhood of the chosen dot is enlarged as under a lens, and only
// its name is written beside it: who the person is stands in a strip under
// the dots, which the parent draws, always in the same place.
//
// A dot moves only when its place or its paint changed, and the lens does
// not glide at all when the person asked for less motion.
const props = defineProps<{
  scene: Scene
  // How many people there are; `scene.paint` has one entry for each.
  people: number
  // The name written beside a chosen dot.
  name: (person: number) => string
}>()
// The chosen person: their place in the list of people, -1 for nobody. A
// click, a tap or a key pins them; a pointer that only passes over does not.
const chosen = defineModel<number>('chosen', { required: true })
const pinned = defineModel<boolean>('pinned', { required: true })

const MINT = '#A9E5CF'
const RING_GREY = '#9DBDB2'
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
const tag = useTemplateRef<HTMLSpanElement>('tag')
const dots: Dot[] = []
let grid: Grid = { cell: 0, cols: 1 }
let width = 0
let height = 0
let bleed = 0
let placed = false
let moving = false
// The lens as it is drawn now: it glides to the chosen dot and opens.
const lens = { x: 0, y: 0, power: 0, open: 0 }
// The number of dots in a row, for whoever walks them by key.
const cols = ref(1)
const tagAt = ref({ transform: 'translate(0, 0)' })

const strength = (fill: Fill | null) => (fill === null ? 0 : fill === 'dim' ? WAITING : 1)

// Gives every dot its target. The first time, and after the box changed its
// size, the dots are put there at once.
function lay() {
  const { list, paint } = props.scene
  while (dots.length < props.people) dots.push({ x: 0, y: 0, r: 0, a: 0, s: 0, e: 0, to: { x: 0, y: 0, r: 0, a: 0, s: 0, e: 0 } })
  if (!width || !height) return
  grid = gridOf(list.length, width, height)
  cols.value = grid.cols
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
  redraw()
}

function frame() {
  const ctx = canvas.value?.getContext('2d')
  if (!ctx) return void (moving = false)
  let unsettled = false
  const settle = (now: number, to: number, ease: number) => {
    if (Math.abs(to - now) < 0.01) return to
    unsettled = true
    return now + (to - now) * ease
  }
  const ease = still.value ? 1 : 0.13
  const glide = still.value ? 1 : 0.24
  // The lens goes to the chosen dot; with nobody chosen it closes where it is.
  const centre = dots[chosen.value]
  if (centre) {
    if (lens.open < 0.02) Object.assign(lens, { x: centre.to.x, y: centre.to.y })
    lens.x = settle(lens.x, centre.to.x, glide)
    lens.y = settle(lens.y, centre.to.y, glide)
    lens.power = settle(lens.power, powerFor(centre.to.r), glide)
  }
  lens.open = settle(lens.open, centre ? 1 : 0, glide)
  const through = { x: lens.x, y: lens.y, power: lens.power * lens.open, radius: LENS_RADIUS }

  ctx.clearRect(-bleed, -bleed, width + 2 * bleed, height + 2 * bleed)
  let ring: { x: number; y: number; r: number } | null = null
  dots.forEach((dot, person) => {
    for (const key of ['x', 'y', 'r', 'a', 's', 'e'] as const) dot[key] = settle(dot[key], dot.to[key], ease)
    const look = props.scene.paint[person]
    if (dot.a < 0.02 || !look) return
    const at = through.power > 0 ? throughLens(dot, through) : dot
    if (person === chosen.value) ring = at
    // A neighbour the lens pushed half out of the canvas is not drawn half.
    else if (at !== dot && !inCanvas(at, width, height, bleed)) return
    const arc = (from: number, to: number, radius = at.r) => {
      ctx.beginPath()
      ctx.arc(at.x, at.y, radius, from, to)
    }
    if (look.kind === 'plain') {
      ctx.globalAlpha = dot.a
      ctx.fillStyle = MINT
      arc(0, 7)
      ctx.fill()
    } else if (look.kind === 'hollow') {
      ctx.globalAlpha = dot.a * 0.8
      ctx.strokeStyle = RING_GREY
      ctx.lineWidth = 1.2
      arc(0, 7, at.r * 0.8)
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
  if (ring) {
    const { x, y, r } = ring as { x: number; y: number; r: number }
    ctx.strokeStyle = '#fff'
    ctx.lineWidth = 2.5
    ctx.beginPath()
    ctx.arc(x, y, r + RING, 0, 7)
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

function choose(person: number, pin: boolean) {
  chosen.value = person
  pinned.value = pin
}
function release() {
  if (chosen.value < 0) return
  choose(-1, false)
}

// Puts the name by the chosen dot: where the dot is going, not where it is
// on the way. Called again whenever the dots are laid anew.
async function placeTag() {
  await nextTick()
  const to = dots[chosen.value]?.to
  if (!tag.value || !to) return
  const at = tagSpot(to, tag.value.offsetWidth, width, bleed)
  tagAt.value = { transform: `translate(${at.x}px, ${at.y}px)` }
}
// The name stands by the chosen dot, and the lens opens over it.
watch(chosen, () => {
  redraw()
  placeTag()
})

// The person whose dot is under the pointer; -1 for none. The dots are
// looked for where they stand without the lens, so the one under the
// pointer does not change while the lens moves the picture.
function under(event: MouseEvent): number {
  const edge = box.value!.getBoundingClientRect()
  const nth = dotAt(event.clientX - edge.left, event.clientY - edge.top, props.scene.list.length, grid)
  return nth < 0 ? -1 : props.scene.list[nth]!
}

// Between two dots the last person stays: they leave only when the pointer
// leaves the dots altogether.
function onMove(event: PointerEvent) {
  if (pinned.value || event.pointerType === 'touch') return
  const person = under(event)
  if (person >= 0 && person !== chosen.value) choose(person, false)
}

function onClick(event: MouseEvent) {
  const person = under(event)
  if (person < 0 || (pinned.value && person === chosen.value)) release()
  else choose(person, true)
}

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape') return release()
  const { list } = props.scene
  const nth = moveTo(event.key, list.indexOf(chosen.value), list.length, grid.cols)
  if (nth === null) return
  event.preventDefault()
  choose(list[nth]!, true)
}

// The focus may go on to the strip or to the step beside the dots: the
// person stays chosen there. Anywhere else lets them go.
function onBlur(event: FocusEvent) {
  if (!(event.relatedTarget as Element | null)?.closest?.('.foot, .work')) release()
}

// A new scene moves the dots. The chosen person stays chosen while their dot
// is still drawn.
watch(
  () => props.scene,
  (scene) => {
    lay()
    if (chosen.value >= 0 && !scene.list.includes(chosen.value)) release()
    else placeTag()
  },
)

let sizes: ResizeObserver | undefined
onMounted(() => {
  sizes = new ResizeObserver(() => {
    const edge = box.value!.getBoundingClientRect()
    if (edge.width === width && edge.height === height) return
    width = edge.width
    height = edge.height
    // The canvas is larger than the box by the bleed on every side, and its
    // origin is the corner of the box: a dot on the edge has room to grow.
    // The stylesheet has the same two sizes under the same width (--bleed),
    // so the canvas is never wider than its pane, not even for one frame
    // while the window is being resized.
    bleed = bleedFor(window.innerWidth)
    const ratio = window.devicePixelRatio || 1
    canvas.value!.width = (width + 2 * bleed) * ratio
    canvas.value!.height = (height + 2 * bleed) * ratio
    canvas.value!.getContext('2d')!.setTransform(ratio, 0, 0, ratio, bleed * ratio, bleed * ratio)
    // A new size is a new place for every dot, not a journey.
    placed = false
    lens.open = 0
    lay()
    placeTag()
  })
  sizes.observe(box.value!)
})
onUnmounted(() => sizes?.disconnect())

defineExpose({ focus: () => box.value?.focus() })
</script>

<template>
  <div
    ref="box"
    class="dots"
    tabindex="0"
    role="application"
    aria-label="Müşteri noktaları. Ok tuşlarıyla gez, Home ve End ile ilk ve son noktaya git, Escape ile bırak. Seçilen kişinin bilgisi noktaların altında yazar."
    data-test="dots"
    :data-dots="scene.list.length"
    :data-cols="cols"
    @pointermove="onMove"
    @pointerleave="pinned || release()"
    @click="onClick"
    @keydown="onKey"
    @blur="onBlur"
  >
    <canvas ref="canvas" aria-hidden="true"></canvas>
    <span v-if="chosen >= 0" ref="tag" class="tag" :style="tagAt" data-test="tag">{{ name(chosen) }}</span>
  </div>
</template>
