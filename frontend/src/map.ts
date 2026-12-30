// The map: the same dots as in crowd.ts, each standing in its person's
// province. These plain functions give the outline of the country, a place
// for every dot, the names of the provinces, the dot under the pointer and
// the dot a key goes to. The component only draws what they return
// (decision 11).
//
// A dot says which province a person is in, not where they live: the record
// has no address finer than that. So the people of a province stand packed
// around its centre, and how far they reach only says how many they are.
import type { Person } from './api'
import { count } from './campaign'
import type { Spot } from './crowd'
import { BORDER, type Place } from './map-border'

// --- The provinces ---

// Where each province of the store's customers has its centre: the
// provincial capital, not the middle of the area. In the order of the seed
// (backend/internal/db/seed.go), spelled as there.
//
// Source: Natural Earth, "Populated Places", 1:10 million, dataset
// ne_10m_populated_places_simple, public domain, read on 2026-12-31 from
// github.com/nvkelso/natural-earth-vector at the commit map-border.ts names,
// sha256 fd3fa867a320cbd5c5b6bb5bc550afeec2939fb2cef688e508007282a55ac42f.
//   https://www.naturalearthdata.com/downloads/10m-cultural-vectors/10m-populated-places/
// Rounded to two decimals. Its point for Kocaeli is called İzmit, and the
// one for Mersin has the older name of the province, Icel.
// The points of İstanbul and Çanakkale fall in the water of the coarser
// border, before any simplification; their dots begin at the nearest land.
export const PROVINCES: ReadonlyMap<string, Place> = new Map<string, Place>([
  ['İstanbul', [28.97, 41.02]],
  ['Ankara', [32.86, 39.93]],
  ['İzmir', [27.15, 38.44]],
  ['Bursa', [29.07, 40.2]],
  ['Antalya', [30.7, 36.89]],
  ['Adana', [35.32, 37.0]],
  ['Konya', [32.47, 37.88]],
  ['Gaziantep', [37.38, 37.08]],
  ['Şanlıurfa', [38.79, 37.17]],
  ['Kocaeli', [29.93, 40.78]],
  ['Mersin', [34.62, 36.8]],
  ['Diyarbakır', [40.23, 37.92]],
  ['Kayseri', [35.49, 38.73]],
  ['Eskişehir', [30.53, 39.79]],
  ['Samsun', [36.34, 41.28]],
  ['Trabzon', [39.72, 40.98]],
  ['Çanakkale', [26.41, 40.15]],
  ['Muğla', [28.36, 37.22]],
])

// People of a city that is not in the list above are not dropped and not put
// on a province that is not theirs. They stand together off the land, in the
// lower left corner, under this name.
export const NOWHERE = 'Haritada yeri yok'

// --- The projection ---

// Equirectangular, true to scale at 39 degrees north, the middle of the
// country: a degree of longitude is drawn cos 39 times as long as one of
// latitude. Turkey spans six degrees of latitude, so widths are off by at
// most 4 per cent at its edges, and the border stays a matter of one
// multiplication.
const SQUEEZE = Math.cos((39 * Math.PI) / 180)
const flat = ([lon, lat]: Place) => ({ x: lon * SQUEEZE, y: -lat })

const RINGS = BORDER.map((ring) => ring.map(flat))
const POINTS = RINGS.flat()
const WEST = Math.min(...POINTS.map((p) => p.x))
const EAST = Math.max(...POINTS.map((p) => p.x))
const NORTH = Math.min(...POINTS.map((p) => p.y))
const SOUTH = Math.max(...POINTS.map((p) => p.y))
// The land inside the rings, in the same units (the shoelace formula).
const LAND = RINGS.reduce(
  (sum, ring) => sum + Math.abs(ring.reduce((s, b, i) => ((a) => s + a.x * b.y - b.x * a.y)(ring.at(i - 1)!), 0)) / 2,
  0,
)
// Room for the line itself around the land.
const MARGIN = 6

// How the flat country lies in a pane: as large as fits, in the middle.
function fitting(width: number, height: number) {
  const scale = Math.max(0, Math.min((width - 2 * MARGIN) / (EAST - WEST), (height - 2 * MARGIN) / (SOUTH - NORTH)))
  return {
    scale,
    at: (p: { x: number; y: number }) => ({
      x: width / 2 + (p.x - (EAST + WEST) / 2) * scale,
      y: height / 2 + (p.y - (SOUTH + NORTH) / 2) * scale,
    }),
  }
}

// --- Where the dots stand ---

// The people of one province on the map.
export interface Town {
  name: string
  // Places in the list that was laid out, the one nearest the centre first.
  list: number[]
  // The dot nearest the centre, and the box around all dots of the province.
  x: number
  y: number
  left: number
  right: number
  top: number
  bottom: number
}

export interface MapView {
  // The border as an SVG path, for `new Path2D(outline)` or a <path>.
  outline: string
  // One for every person, in the order they were given.
  spots: Spot[]
  // Only provinces that have somebody.
  towns: Town[]
}

// How much of the land the dots may cover: the people of the largest
// province, and everybody. With more, İstanbul spreads over half the west;
// with less, the dots of 5,000 people are too small to see.
const LARGEST = 0.06
const EVERYBODY = 0.25
// Few dots do not grow without limit, as in crowd.ts, but a map has to stay
// readable under them.
const WIDEST = 11

const SEA = 0
const GROUND = 1
const TAKEN = 2

// Lays people out on a map that fills a pane. Which province they are in is
// all that is asked, so the same list in the same pane always gives the same
// map: nothing here is random.
//
// The pane is cut into square cells, as in crowd.ts, and a dot takes a whole
// cell of land. So no two dots overlap, whatever their provinces, and nobody
// from a known province stands in the sea or abroad.
export function mapOf(people: Pick<Person, 'city'>[], width: number, height: number): MapView {
  const { scale, at } = fitting(width, height)
  if (scale <= 0) return { outline: '', spots: people.map(() => ({ x: 0, y: 0, r: 0 })), towns: [] }

  // Rounded once, for the line and for the dots: a dot is inside the line
  // that is drawn.
  const tenth = (n: number) => Math.round(n * 10) / 10
  const rings = RINGS.map((ring) => ring.map(at).map(({ x, y }) => ({ x: tenth(x), y: tenth(y) })))
  const outline = rings.map((ring) => `M${ring.map((p) => `${p.x} ${p.y}`).join('L')}Z`).join('')

  const lists = new Map([...PROVINCES.keys(), NOWHERE].map((name) => [name, [] as number[]]))
  people.forEach(({ city }, i) => lists.get(PROVINCES.has(city) ? city : NOWHERE)!.push(i))
  // The smallest first: Kocaeli keeps the cells around its own centre, and
  // İstanbul, ten times as many, goes around it.
  const groups = [...lists]
    .filter(([, list]) => list.length > 0)
    .sort((a, b) => a[1].length - b[1].length)
    .map(([name, list]) => ({ name, list, home: PROVINCES.has(name) ? at(flat(PROVINCES.get(name)!)) : { x: 0, y: height } }))
  if (groups.length === 0) return { outline, spots: [], towns: [] }

  const land = LAND * scale * scale
  let cell = Math.min(WIDEST, Math.sqrt((land * LARGEST) / groups.at(-1)!.list.length), Math.sqrt((land * EVERYBODY) / people.length))
  let cells = share(groups, rings, cell, width, height)
  // Only in a very small pane do the cells not suffice at once.
  while (!cells) cells = share(groups, rings, (cell *= 0.9), width, height)

  const spots: Spot[] = new Array(people.length)
  const towns = groups.map(({ name, list }, g): Town => {
    const own = cells[g]!
    list.forEach((person, i) => (spots[person] = { ...own[i]!, r: cell * 0.34 }))
    const xs = own.map((c) => c.x)
    const ys = own.map((c) => c.y)
    const half = cell / 2
    return {
      name,
      list,
      ...own[0]!,
      left: Math.min(...xs) - half,
      right: Math.max(...xs) + half,
      top: Math.min(...ys) - half,
      bottom: Math.max(...ys) + half,
    }
  })
  return { outline, spots, towns }
}

type Point = { x: number; y: number }

// Gives every group as many cells as it has people: the free ones nearest
// its home, the nearest first. Null when there are not enough cells.
function share(groups: { name: string; list: number[]; home: Point }[], rings: Point[][], cell: number, width: number, height: number) {
  const cols = Math.floor(width / cell)
  const rows = Math.floor(height / cell)
  const state = new Uint8Array(cols * rows)
  for (let row = 0; row < rows; row++) {
    // Along the middle of the row every crossing of the border goes from
    // the sea to the land or back.
    const y = (row + 0.5) * cell
    const crossings = rings.flatMap((ring) => crossingsOf(ring, y)).sort((a, b) => a - b)
    for (let i = 0; i + 1 < crossings.length; i += 2)
      for (let col = Math.ceil(crossings[i]! / cell - 0.5); (col + 0.5) * cell < crossings[i + 1]!; col++) state[row * cols + col] = GROUND
  }

  const given: Point[][] = []
  for (const { name, list, home } of groups) {
    const own = nearestCells(state, cols, rows, home.x / cell - 0.5, home.y / cell - 0.5, name === NOWHERE ? SEA : GROUND, list.length)
    if (!own) return null
    // The cells around the group stay empty, so two provinces that touch are
    // still seen as two.
    for (const at of own)
      for (let row = Math.max(0, Math.floor(at / cols) - 1); row <= Math.min(rows - 1, Math.floor(at / cols) + 1); row++)
        for (let col = Math.max(0, (at % cols) - 1); col <= Math.min(cols - 1, (at % cols) + 1); col++) state[row * cols + col] = TAKEN
    given.push(own.map((at) => ({ x: ((at % cols) + 0.5) * cell, y: (Math.floor(at / cols) + 0.5) * cell })))
  }
  return given
}

// Where a level line meets a ring.
function crossingsOf(ring: Point[], y: number): number[] {
  return ring.flatMap((b, i) => {
    const a = ring.at(i - 1)!
    return a.y > y === b.y > y ? [] : [a.x + ((y - a.y) / (b.y - a.y)) * (b.x - a.x)]
  })
}

// The n cells of a kind nearest a point, looked for in a circle that is
// widened until it holds enough of them.
function nearestCells(state: Uint8Array, cols: number, rows: number, x: number, y: number, kind: number, n: number): number[] | null {
  for (let reach = Math.sqrt(n) + 2; ; reach *= 1.5) {
    const found: { at: number; far: number }[] = []
    for (let row = Math.max(0, Math.ceil(y - reach)); row <= Math.min(rows - 1, y + reach); row++)
      for (let col = Math.max(0, Math.ceil(x - reach)); col <= Math.min(cols - 1, x + reach); col++) {
        const far = Math.hypot(col - x, row - y)
        if (far <= reach && state[row * cols + col] === kind) found.push({ at: row * cols + col, far })
      }
    if (found.length >= n)
      return found
        .sort((a, b) => a.far - b.far || a.at - b.at)
        .slice(0, n)
        .map((c) => c.at)
    if (reach > cols + rows) return null
  }
}

// --- The names of the provinces ---

// A province and the number of its people. `left` is for when fewer of them
// still count than have a dot, while the rules are being read.
export const nameOf = (town: Town, left = town.list.length) => `${town.name} ${count(left)}`

export interface Name {
  town: Town
  // The upper left corner of the text.
  x: number
  y: number
}

// Where the names stand: under the dots of the province, above or beside
// them, wherever the name covers the fewest dots, inside the pane and never
// over another name or the middle of another province: there it would read
// as the name of that one. The province with the most people chooses first; a name
// with no room is left out, and the strip still says it for each person.
// `widthOf` measures a name in the font it is drawn in, and `line` is the
// height of that font's line.
export function namesOf({ towns, spots }: MapView, widthOf: (town: Town) => number, line: number, width: number, height: number): Name[] {
  const placed: (Name & { wide: number })[] = []
  for (const town of [...towns].sort((a, b) => b.list.length - a.list.length)) {
    const wide = widthOf(town)
    const middle = Math.max(0, Math.min(width - wide, town.x - wide / 2))
    const covers = (x: number, y: number) =>
      spots.reduce((n, spot) => n + Number(spot.x > x && spot.x < x + wide && spot.y > y && spot.y < y + line), 0)
    const [best] = [
      { x: middle, y: town.bottom + 1 },
      { x: middle, y: town.top - line - 1 },
      { x: town.right + 3, y: town.y - line / 2 },
      { x: town.left - wide - 3, y: town.y - line / 2 },
    ]
      .filter(
        ({ x, y }) =>
          x >= 0 &&
          x + wide <= width &&
          y >= 0 &&
          y + line <= height &&
          !towns.some((other) => other !== town && other.x > x && other.x < x + wide && other.y > y && other.y < y + line) &&
          placed.every((other) => x >= other.x + other.wide || x + wide <= other.x || y >= other.y + line || y + line <= other.y),
      )
      .map((place) => ({ ...place, over: covers(place.x, place.y) }))
      // Of two that cover as many, the one named first.
      .sort((a, b) => a.over - b.over)
    if (best) placed.push({ town, x: best.x, y: best.y, wide })
  }
  return placed.map(({ town, x, y }) => ({ town, x, y }))
}

// --- Finding a dot ---

// How far from a dot the pointer still means it: on a map the dots are
// smaller than a pointer, and there is empty land between them.
const NEAR = 18

// The dot nearest a point; -1 when there is none near it. In place of dotAt.
export function spotAt(x: number, y: number, spots: Spot[]): number {
  let best = -1
  let least = NEAR
  spots.forEach((spot, nth) => {
    const far = Math.hypot(spot.x - x, spot.y - y)
    if (far < least) [best, least] = [nth, far]
  })
  return best
}

// Where a key takes the selection, in place of moveTo: an arrow goes to the
// nearest dot that lies more in its direction than to the side, and over the
// empty land to the next province. Null for a key that does not move it.
export function walkTo(key: string, at: number, spots: Spot[]): number | null {
  if (spots.length === 0) return null
  if (key === 'Home') return 0
  if (key === 'End') return spots.length - 1
  const way = ({ ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] } as Record<string, [number, number]>)[key]
  if (!way) return null
  const from = spots[at]
  if (!from) return 0
  let best = at
  let least = Infinity
  spots.forEach((spot, nth) => {
    const dx = spot.x - from.x
    const dy = spot.y - from.y
    const ahead = dx * way[0] + dy * way[1]
    const aside = Math.abs(dx * way[1] + dy * way[0])
    const far = Math.hypot(dx, dy)
    if (ahead > 0 && aside <= ahead && far < least) [best, least] = [nth, far]
  })
  return best
}
