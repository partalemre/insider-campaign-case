<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'
import {
  bleedFor,
  counts,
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
  type Spot,
  type View,
} from './crowd'
import {
  CHOSEN,
  citiesOf,
  loupeOf,
  mapOf,
  nameOf,
  namesOf,
  pointAt,
  underLoupe,
  walkTo,
  type City,
  type Loupe,
  type MapView,
  type Name,
} from './map'
import { count } from './campaign'
import { still } from './motion'

// Draws the dots of a scene on a canvas and lets one be chosen, with the
// pointer, a finger or the arrow keys. Which dots, in what order and how they
// are painted, and how the lens bends them, is decided in crowd.ts, and where
// they stand on the map in map.ts; this component only moves them there.
//
// The same dots have two views: side by side, or each in its city. Their
// paint and the chosen person are the same in both.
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
const LAND = '#17493F'
const BORDER = '#4E8878'
const PINE = '#0E3B32'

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

const VIEWS: [View, string][] = [
  ['kisiler', 'Kişiler'],
  ['harita', 'Harita'],
]
const view = ref<View>('kisiler')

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
// The lens as it is drawn now: it glides to its dot and opens. The dot is the
// chosen one, except on the map: there the pointer chooses among the dots the
// lens has opened, and the lens stays.
const lens = { x: 0, y: 0, power: 0, open: 0 }
let under = -1

// The map as it was laid last, for whom, and how much of it is seen: it fades
// in and out as the dots go to their places. `loupe` is the lens of the map
// over its dot, wide open.
let map: (MapView & { names: Name[]; land: Path2D; of: number[]; width: number; height: number }) | null = null
let seen = 0
let loupe: Loupe | null = null
const cities = ref<City[]>([])
const below = computed(() =>
  (
    [
      ['no room', 'Adı haritaya sığmayan'],
      ['no place', 'Haritada yeri olmayan'],
    ] as const
  )
    .map(([at, lead]) => ({ lead, list: cities.value.filter((city) => city.at === at).map((city) => `${city.name} ${count(city.n)}`) }))
    .filter((line) => line.list.length > 0),
)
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
  const spots = view.value === 'harita' ? layMap().spots : null
  const drawn = new Uint8Array(props.people)
  list.forEach((person, nth) => {
    Object.assign(dots[person]!.to, spots ? spots[nth] : spotOf(nth, grid))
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

// The names on the map are as large as there is room for them.
const font = () => (width < 480 ? 11 : 13)
const setFont = (ctx: CanvasRenderingContext2D) => (ctx.font = `600 ${font()}px "Public Sans", sans-serif`)

// The map of the people of the scene. A new scene with the same people, as
// they come while messages go out, stands where it stood.
function layMap(): MapView {
  const { list, paint } = props.scene
  const lives = list.map((person) => props.scene.cities[person]!)
  if (!map || map.width !== width || map.height !== height || map.of.length !== list.length || list.some((person, nth) => person !== map!.of[nth])) {
    // The lines under the map keep their room, so it does not move when a
    // city has to be written there.
    const room = Math.max(0, height - (width < 560 ? 48 : 34))
    const laid = mapOf(lives.map((city) => ({ city })), width, room)
    const ctx = canvas.value!.getContext('2d')!
    setFont(ctx)
    const names = namesOf(laid, (town) => ctx.measureText(nameOf(town)).width, font() + 3, width, room)
    map = { ...laid, names, land: new Path2D(laid.outline), of: list, width, height }
  }
  cities.value = citiesOf(lives, list.map((person) => counts(paint[person])), map.names)
  return map
}

// Puts the lens over a person: the map has its own, for the dots of their city.
function lensOver(person: number) {
  under = person
  const nth = view.value === 'harita' && map ? map.of.indexOf(person) : -1
  loupe = nth < 0 ? null : loupeOf(map!, nth, width, height)
}

function drawMap(ctx: CanvasRenderingContext2D) {
  ctx.globalAlpha = seen
  ctx.fillStyle = LAND
  ctx.strokeStyle = BORDER
  ctx.lineWidth = 1.2
  ctx.fill(map!.land)
  ctx.stroke(map!.land)
}

// The names stand over the dots, with an edge in the colour of the pane.
function drawNames(ctx: CanvasRenderingContext2D) {
  setFont(ctx)
  ctx.globalAlpha = seen
  ctx.textAlign = 'center'
  ctx.textBaseline = 'top'
  ctx.lineJoin = 'round'
  ctx.lineWidth = 4
  ctx.strokeStyle = PINE
  for (const { town, x, y } of map!.names) {
    const n = cities.value.find((city) => city.name === town.name)?.n ?? 0
    // Centred in the room of the longest number the name can have.
    const at = [nameOf(town, n), x + ctx.measureText(nameOf(town)).width / 2, y + 2] as const
    ctx.fillStyle = n > 0 ? '#fff' : RING_GREY
    ctx.strokeText(...at)
    ctx.fillText(...at)
  }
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
  // The lens goes to its dot; with nobody chosen it closes where it is.
  const centre = chosen.value < 0 ? undefined : dots[under]
  if (centre) {
    const { x, y } = loupe ?? centre.to
    if (lens.open < 0.02) Object.assign(lens, { x, y })
    lens.x = settle(lens.x, x, glide)
    lens.y = settle(lens.y, y, glide)
    lens.power = settle(lens.power, powerFor(centre.to.r), glide)
  }
  lens.open = settle(lens.open, centre ? 1 : 0, glide)
  const through = { x: lens.x, y: lens.y, power: lens.power * lens.open, radius: LENS_RADIUS }

  seen = settle(seen, view.value === 'harita' ? 1 : 0, ease)

  ctx.clearRect(-bleed, -bleed, width + 2 * bleed, height + 2 * bleed)
  if (seen > 0 && map) drawMap(ctx)
  let ring: { x: number; y: number; r: number } | null = null
  dots.forEach((dot, person) => {
    for (const key of ['x', 'y', 'r', 'a', 's', 'e'] as const) dot[key] = settle(dot[key], dot.to[key], ease)
    const at = !loupe && through.power > 0 ? throughLens(dot, through) : dot
    // A neighbour the lens pushed half out of the canvas is not drawn half.
    if (person !== chosen.value && at !== dot && !inCanvas(at, width, height, bleed)) return
    draw(dot, person, at)
  })
  if (seen > 0 && map) drawNames(ctx)
  // The lens of the map lies over everything else.
  if (loupe && map && lens.open > 0) {
    const { x, y } = lens
    const now = { ...loupe, x, y, zoom: 1 + (loupe.zoom - 1) * lens.open, reach: loupe.reach * lens.open }
    ctx.globalAlpha = 1
    ctx.fillStyle = PINE
    ctx.strokeStyle = RING_GREY
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.arc(x, y, now.reach, 0, 7)
    ctx.fill()
    ctx.stroke()
    for (const nth of loupe.town.list) {
      const person = map.of[nth]!
      const at = underLoupe(dots[person]!, now)
      if (at) draw(dots[person]!, person, person === chosen.value ? { ...at, r: at.r * CHOSEN } : at)
    }
  }

  // Draws a person at a place: where their dot is, or where a lens shows it.
  function draw(dot: Dot, person: number, at: Spot) {
    if (!ctx) return
    const look = props.scene.paint[person]
    if (dot.a < 0.02 || !look) return
    if (person === chosen.value) ring = at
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
  }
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

// `moves` is whether the lens goes to them too.
function choose(person: number, pin: boolean, moves = true) {
  if (moves && person >= 0) lensOver(person)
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
  // On the map it stands clear of the whole lens, so it covers none of the
  // dots the pointer may go to next.
  const to = loupe ? { x: loupe.x, y: loupe.y, r: loupe.reach / 1.25 } : dots[chosen.value]?.to
  if (chosen.value < 0 || !tag.value || !to) return
  const at = tagSpot(to, tag.value.offsetWidth, width, bleed)
  tagAt.value = { transform: `translate(${at.x}px, ${at.y}px)` }
}
// The name stands by the chosen dot, and the lens opens over it.
watch(chosen, () => {
  redraw()
  placeTag()
})

// The person whose dot is under the pointer, -1 for none, and whether the
// lens goes to them. Side by side the dots are looked for where they stand
// without the lens, so the one under the pointer does not change while the
// lens moves the picture; on the map, where the lens shows them (pointAt).
function pointed(event: MouseEvent): { person: number; moves: boolean } {
  const edge = box.value!.getBoundingClientRect()
  const [x, y] = [event.clientX - edge.left, event.clientY - edge.top]
  const { nth, moves } =
    view.value === 'harita' && map
      ? pointAt(map, chosen.value < 0 ? null : loupe, x, y)
      : { nth: dotAt(x, y, props.scene.list.length, grid), moves: true }
  return { person: props.scene.list[nth] ?? -1, moves }
}

// Between two dots the last person stays: they leave only when the pointer
// leaves the dots altogether.
function onMove(event: PointerEvent) {
  if (pinned.value || event.pointerType === 'touch') return
  const { person, moves } = pointed(event)
  if (person >= 0 && person !== chosen.value) choose(person, false, moves)
}

function onClick(event: MouseEvent) {
  const { person, moves } = pointed(event)
  if (person < 0 || (pinned.value && person === chosen.value)) release()
  else choose(person, true, moves)
}

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape') return release()
  const { list } = props.scene
  const at = list.indexOf(chosen.value)
  const nth = view.value === 'harita' && map ? walkTo(event.key, at, map.spots) : moveTo(event.key, at, list.length, grid.cols)
  if (nth === null) return
  event.preventDefault()
  choose(list[nth]!, true)
}

// The focus may go on to the strip, to the step beside the dots or to the two
// views: the person stays chosen there. Anywhere else lets them go.
function onBlur(event: FocusEvent) {
  if (!(event.relatedTarget as Element | null)?.closest?.('.foot, .work, .views')) release()
}

// A new scene moves the dots. The chosen person stays chosen while their dot
// is still drawn.
watch(
  () => props.scene,
  (scene) => {
    const before = map
    lay()
    if (chosen.value < 0) return
    if (!scene.list.includes(chosen.value)) return release()
    if (view.value === 'harita' && map !== before) lensOver(chosen.value)
    placeTag()
  },
)

// The other view: every dot goes to its place there, and the chosen person
// stays chosen, with the lens over them.
watch(view, () => {
  lay()
  lensOver(chosen.value)
  placeTag()
})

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
    lensOver(chosen.value)
    placeTag()
  })
  sizes.observe(box.value!)
})
onUnmounted(() => sizes?.disconnect())

defineExpose({ focus: () => box.value?.focus() })
</script>

<template>
  <div class="view">
    <!-- A click leaves the focus where it was: on the dots, it holds the chosen person. -->
    <div class="views" role="group" aria-label="Müşterilerin görünüşü" @mousedown.prevent>
      <button v-for="[one, label] in VIEWS" :key="one" type="button" :aria-pressed="view === one" @click="view = one">{{ label }}</button>
    </div>
    <div
      ref="box"
      class="dots"
      tabindex="0"
      role="application"
      :aria-label="
        view === 'harita'
          ? 'Müşteri haritası. Ok tuşları o yöndeki en yakın kişiye, şehrin kenarında o yöndeki şehre gider. Escape ile bırak. Seçilen kişinin bilgisi haritanın altında yazar.'
          : 'Müşteri noktaları. Ok tuşlarıyla gez, Home ve End ile ilk ve son noktaya git, Escape ile bırak. Seçilen kişinin bilgisi noktaların altında yazar.'
      "
      data-test="dots"
      :data-view="view"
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
    <template v-if="view === 'harita'">
      <!-- The names on the map are a picture: here every city is a word. -->
      <ul class="hidden" aria-label="Şehirler" data-test="cities">
        <li v-for="city in cities" :key="city.name" :data-n="city.n">{{ city.name }} {{ count(city.n) }}</li>
      </ul>
      <div class="below" aria-hidden="true" data-test="below">
        <p v-for="line in below" :key="line.lead">{{ line.lead }}: {{ line.list.join(', ') }}</p>
      </div>
    </template>
  </div>
</template>

<style scoped>
.view{position:relative;min-height:0;display:grid;grid-template:minmax(0,1fr) / minmax(0,1fr)}
/* Under the big number, in room that was empty: the dots stand where they
   stood before there were two views. */
.views{position:absolute;left:0;bottom:calc(100% + 6px);z-index:2;display:flex;border:1px solid #6FA091;border-radius:8px;overflow:hidden}
.views button{background:var(--pine);border:0;color:#fff;padding:5px 11px;font-size:13px;line-height:18px;font-weight:600}
.views button[aria-pressed=true]{background:#fff;color:var(--pine)}
.views button:focus-visible{outline-offset:-4px}
.views button[aria-pressed=true]:focus-visible{outline-color:var(--pine)}
/* A phone has 33 pixels between the number and the dots. */
@media (max-width:860px){
  .views{bottom:calc(100% + 3px)}
  .views button{padding:3px 11px}
}
.below{position:absolute;inset:auto 0 0;z-index:1;pointer-events:none;color:var(--on-pine);font-size:12px;line-height:16px}
</style>
