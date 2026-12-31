import { expect, test } from 'vitest'
import { counts, dotAt, gridOf, OUT, LENS_RADIUS, sceneOf, spotOf } from './crowd'
import type { Person, Verdict } from './api'
import { BORDER } from './map-border'
import { citiesOf, loupeOf, mapOf, nameOf, namesOf, NOWHERE, pointAt, PROVINCES, spotAt, underLoupe, walkTo, type MapView } from './map'

// The cities of the seed and how many of a hundred people live in each
// (backend/internal/db/seed.go).
const SEED: [string, number][] = [
  ['İstanbul', 30],
  ['Ankara', 12],
  ['İzmir', 10],
  ['Bursa', 6],
  ['Antalya', 5],
  ['Adana', 4],
  ['Konya', 4],
  ['Gaziantep', 4],
  ['Şanlıurfa', 3],
  ['Kocaeli', 3],
  ['Mersin', 3],
  ['Diyarbakır', 3],
  ['Kayseri', 3],
  ['Eskişehir', 2],
  ['Samsun', 2],
  ['Trabzon', 2],
  ['Çanakkale', 2],
  ['Muğla', 2],
]
const from = (city: string, n: number) => Array.from({ length: n }, () => ({ city }))
const hundred = SEED.flatMap(([city, n]) => from(city, n))
const everybody = Array.from({ length: 50 }, () => hundred).flat()

// A wide screen, a phone, and a pane taller than the country.
const PANES = [
  [640, 420],
  [339, 200],
  [500, 900],
] as const

// The rings back out of the path, so what is tested is what is drawn.
const ringsOf = (outline: string) =>
  outline
    .split('M')
    .slice(1)
    .map((ring) =>
      ring
        .replace('Z', '')
        .split('L')
        .map((point) => point.split(' ').map(Number) as [number, number]),
    )

// Whether a point is on land, asked with a line straight down. The map
// itself asks along its rows.
const onLand = (outline: string, { x, y }: { x: number; y: number }) =>
  ringsOf(outline)
    .flatMap((ring) => ring.map((b, i) => [ring.at(i - 1)!, b] as const))
    .filter(([a, b]) => a[0] > x !== b[0] > x && a[1] + ((x - a[0]) / (b[0] - a[0])) * (b[1] - a[1]) > y).length %
    2 ===
  1

// Where a city is in the drawing, worked out from the edges of the border.
function homesIn(outline: string) {
  const edges = (values: number[]) => [Math.min(...values), Math.max(...values)] as const
  const [drawn, real] = [ringsOf(outline).flat(), BORDER.flat()]
  const along = (axis: 0 | 1) => {
    const [from, to] = [edges(real.map((p) => p[axis])), edges(drawn.map((p) => p[axis]))]
    const part = (value: number) => (value - from[0]) / (from[1] - from[0])
    return (value: number) => to[0] + (axis === 0 ? part(value) : 1 - part(value)) * (to[1] - to[0])
  }
  const [x, y] = [along(0), along(1)]
  return (city: string) => ((place) => ({ x: x(place[0]), y: y(place[1]) }))(PROVINCES.get(city)!)
}

// The shortest way between two dots, looked for among near columns only.
function closest({ spots }: MapView) {
  const sorted = [...spots].sort((a, b) => a.x - b.x)
  let least = Infinity
  sorted.forEach((a, i) => {
    for (let j = i + 1; j < sorted.length && sorted[j]!.x - a.x < least; j++) least = Math.min(least, Math.hypot(sorted[j]!.x - a.x, sorted[j]!.y - a.y))
  })
  return least
}

test.each(PANES)('the outline is closed, inside a pane of %i by %i, and as large as fits', (width, height) => {
  const { outline } = mapOf([], width, height)
  expect(outline).toMatch(/^(M[\d. L]+Z){3}$/)
  const points = ringsOf(outline).flat()
  const xs = points.map(([x]) => x)
  const ys = points.map(([, y]) => y)
  expect(Math.min(...xs, ...ys)).toBeGreaterThanOrEqual(0)
  expect(Math.max(...xs)).toBeLessThanOrEqual(width)
  expect(Math.max(...ys)).toBeLessThanOrEqual(height)
  // Six pixels of room on both sides, in one direction at least.
  expect(Math.min(width - (Math.max(...xs) - Math.min(...xs)), height - (Math.max(...ys) - Math.min(...ys)))).toBeCloseTo(12, 0)
})

test('every city of the seed has a place, inside the outline and on its own side of the country', () => {
  expect([...PROVINCES.keys()]).toEqual(SEED.map(([city]) => city))
  const { outline, towns } = mapOf(hundred, 640, 420)
  expect(towns.map((town) => town.name).sort()).toEqual(SEED.map(([city]) => city).sort())
  for (const town of towns) expect(onLand(outline, town), town.name).toBe(true)
  const at = (name: string) => towns.find((town) => town.name === name)!
  expect(at('İzmir').x).toBeLessThan(at('Ankara').x)
  expect(at('Ankara').x).toBeLessThan(at('Diyarbakır').x)
  expect(at('Samsun').y).toBeLessThan(at('Kayseri').y)
  expect(at('Kayseri').y).toBeLessThan(at('Mersin').y)
})

test.each(PANES)('5,000 people in %i by %i: a dot for each, nearest to its own city, none over another', (width, height) => {
  const map = mapOf(everybody, width, height)
  expect(map.spots).toHaveLength(5000)
  // Every person is in exactly one province, their own.
  expect(map.towns.flatMap((town) => town.list).sort((a, b) => a - b)).toEqual(everybody.map((_person, i) => i))
  for (const town of map.towns) for (const i of town.list) expect(everybody[i]!.city).toBe(town.name)
  // Nobody stands where they would be read as somebody of the next city.
  const home = homesIn(map.outline)
  const cell = map.spots[0]!.r / 0.34
  for (const town of map.towns)
    for (const i of town.list) {
      const far = (name: string) => Math.hypot(home(name).x - map.spots[i]!.x, home(name).y - map.spots[i]!.y)
      for (const [name] of SEED) expect(far(town.name), `${town.name}, ${name}`).toBeLessThan(far(name) + cell)
    }
  // The sea is for those the land has no room for, on the coast.
  for (const inland of ['Ankara', 'Konya', 'Kayseri', 'Eskişehir', 'Diyarbakır'])
    for (const i of map.towns.find((town) => town.name === inland)!.list) expect(onLand(map.outline, map.spots[i]!)).toBe(true)
  // The dots of crowd.ts have a radius of 0.34 of the way between two.
  expect(closest(map)).toBeGreaterThanOrEqual(map.spots[0]!.r / 0.34 - 1e-6)
})

test('the same people in the same pane stand where they stood', () => {
  expect(mapOf(everybody, 640, 420)).toEqual(mapOf(everybody, 640, 420))
})

test('a province with many people spreads around its centre, and no further than it must', () => {
  const reach = (n: number) => {
    const { spots, towns } = mapOf([...from('Ankara', n), ...from('İzmir', 1000)], 640, 420)
    const { x, y } = towns.find((town) => town.name === 'Ankara')!
    return { far: Math.max(...spots.slice(0, n).map((spot) => Math.hypot(spot.x - x, spot.y - y))), cell: spots[0]!.r / 0.34 }
  }
  const [few, many] = [reach(50), reach(800)]
  expect(many.far).toBeGreaterThan(few.far * 3)
  // A full circle of 800 cells has this radius; a cell and a half for its ragged edge.
  expect(many.far).toBeLessThan((Math.sqrt(800 / Math.PI) + 1.5) * many.cell)
})

test('few people do not become large dots', () => {
  const { spots } = mapOf(from('Konya', 1), 640, 420)
  expect(spots).toHaveLength(1)
  expect(spots[0]!.r).toBeCloseTo(11 * 0.34)
})

test('people of a city the map does not know stand together off the land, under a name that says so', () => {
  const { outline, spots, towns } = mapOf([...hundred, ...from('Paris', 5), ...from('', 5)], 640, 420)
  const nowhere = towns.find((town) => town.name === NOWHERE)!
  expect(nowhere.list).toEqual([100, 101, 102, 103, 104, 105, 106, 107, 108, 109])
  for (const i of nowhere.list) {
    expect(onLand(outline, spots[i]!)).toBe(false)
    expect(spots[i]!.x).toBeLessThan(100)
    expect(spots[i]!.y).toBeGreaterThan(320)
  }
})

test('a pane with no room, a very small one and an empty list are no trouble', () => {
  expect(mapOf(hundred, 0, 0)).toEqual({ outline: '', spots: hundred.map(() => ({ x: 0, y: 0, r: 0 })), towns: [] })
  expect(new Set(mapOf(hundred, 40, 30).spots.map((spot) => `${spot.x} ${spot.y}`)).size).toBe(100)
  expect(mapOf([], 640, 420)).toMatchObject({ spots: [], towns: [] })
})

test.each(PANES)('the names in %i by %i stay in the pane and off one another', (width, height) => {
  const map = mapOf(everybody, width, height)
  const wide = (town: MapView['towns'][number]) => nameOf(town).length * 6
  const names = namesOf(map, wide, 14, width, height)
  expect(names.map((name) => name.town.name)).toContain('İstanbul')
  names.forEach((a, i) => {
    // Not over the middle of a province it does not name.
    const under = map.towns.filter((town) => town.x > a.x && town.x < a.x + wide(a.town) && town.y > a.y && town.y < a.y + 14)
    expect(under.filter((town) => town !== a.town)).toEqual([])
    expect(a.x >= 0 && a.y >= 0 && a.x + wide(a.town) <= width && a.y + 14 <= height).toBe(true)
    for (const b of names.slice(i + 1))
      expect(a.x + wide(a.town) <= b.x || b.x + wide(b.town) <= a.x || a.y + 14 <= b.y || b.y + 14 <= a.y, `${a.town.name}, ${b.town.name}`).toBe(true)
  })
})

test('a name says how many people the province has, or how many are still in', () => {
  const town = mapOf(from('İstanbul', 1500), 640, 420).towns[0]!
  expect(nameOf(town)).toBe('İstanbul 1.500')
  expect(nameOf(town, 426)).toBe('İstanbul 426')
})

test('the dot nearest the pointer is found, and none far out at sea', () => {
  const { spots } = mapOf(everybody, 640, 420)
  for (const nth of [0, 77, 4999]) expect(spotAt(spots[nth]!.x + 0.2, spots[nth]!.y - 0.2, spots)).toBe(nth)
  expect(spotAt(320, 5, spots)).toBe(-1)
})

test('the arrow keys go to the next dot and over the empty land, and reach everybody', () => {
  const { spots } = mapOf(hundred, 640, 420)
  expect(walkTo('ArrowRight', -1, spots)).toBe(0)
  expect(walkTo('Home', 5, spots)).toBe(0)
  expect(walkTo('End', 5, spots)).toBe(99)
  expect(walkTo('a', 5, spots)).toBeNull()
  expect(walkTo('ArrowLeft', 0, [])).toBeNull()
  const east = spots.reduce((best, spot, i) => (spot.x > spots[best]!.x ? i : best), 0)
  expect(walkTo('ArrowRight', east, spots)).toBe(east)

  const met = new Set([0])
  for (const at of met) for (const key of ['ArrowRight', 'ArrowLeft', 'ArrowDown', 'ArrowUp']) met.add(walkTo(key, at, spots)!)
  expect(met.size).toBe(100)
})

// --- The map on the screen ---

const ARROWS = { ArrowRight: [1, 0], ArrowLeft: [-1, 0], ArrowDown: [0, 1], ArrowUp: [0, -1] } as const
const width6 = (town: MapView['towns'][number]) => nameOf(town).length * 6
const persons = everybody.map(({ city }, id): Person => ({ id, city }) as Person)
// Every third person is put out by the first rule.
const verdicts = persons.map(({ id }): Verdict => ({ failed: id % 3 ? [] : [1], values: [], why_sms: '', why_email: '', sms: '', email: '' }) as unknown as Verdict)
const matching = verdicts.filter((v) => v.failed.length === 0).length

test.each([
  ['only those who fit', { step: 'kitle', revealed: null, showOut: false }],
  ['the others shown beside them', { step: 'kitle', revealed: null, showOut: true }],
  ['while the rules are read', { step: 'kitle', revealed: 1, showOut: false }],
  ['what each will get', { step: 'mesajlar', revealed: null, showOut: false }],
] as const)('the numbers of the cities add up to the audience: %s', (_name, showing) => {
  const scene = sceneOf(persons, verdicts, { ...showing, rules: [1] })
  const lives = scene.list.map((person) => scene.cities[person]!)
  for (const [width, height] of PANES) {
    const map = mapOf(lives.map((city) => ({ city })), width, height)
    const cities = citiesOf(lives, scene.list.map((person) => counts(scene.paint[person])), namesOf(map, width6, 14, width, height))
    expect(cities.reduce((sum, city) => sum + city.n, 0)).toBe(matching)
    for (const city of cities) expect(city.n, city.name).toBe(persons.filter((p, i) => p.city === city.name && verdicts[i]!.failed.length === 0).length)
  }
})

test('a city is written once: on the map, or below it when its name or the city itself has no place there', () => {
  const lives = [...hundred, ...from('Paris', 2), ...from('', 1)].map((p) => p.city)
  const map = mapOf(lives.map((city) => ({ city })), 339, 152)
  const names = namesOf(map, width6, 14, 339, 152)
  const cities = citiesOf(lives, lives.map(() => true), names)
  expect(cities).toHaveLength(20)
  expect(cities.filter((city) => city.at === 'map').map((city) => city.name).sort()).toEqual(names.map((name) => name.town.name).sort())
  expect(cities.some((city) => city.at === 'no room')).toBe(true)
  expect(cities.filter((city) => city.at === 'no place')).toEqual([
    { name: 'Paris', n: 2, at: 'no place' },
    { name: 'Şehri kayıtlı değil', n: 1, at: 'no place' },
  ])
})

test('a person who is only shown beside the audience does not count', () => {
  expect([1, OUT].map((alpha) => counts({ kind: 'plain', alpha }))).toEqual([true, false])
  expect(counts({ kind: 'hollow' })).toBe(true)
  expect(counts(undefined)).toBe(false)
})

test('the same person is behind their dot in both views, with the same paint', () => {
  const scene = sceneOf(persons, verdicts, { step: 'mesajlar', revealed: null, rules: [1], showOut: false })
  const grid = gridOf(scene.list.length, 640, 420)
  const map = mapOf(scene.list.map((person) => ({ city: scene.cities[person]! })), 640, 420)
  for (const person of [1, 700, 2500, 4999]) {
    const nth = scene.list.indexOf(person)
    const beside = spotOf(nth, grid)
    expect(scene.list[dotAt(beside.x, beside.y, scene.list.length, grid)]).toBe(person)
    expect(scene.list[pointAt(map, null, map.spots[nth]!.x, map.spots[nth]!.y).nth]).toBe(person)
  }
})

test.each(PANES)('under the lens in %i by %i the dot that is seen is the one chosen, and the lens stays', (width, height) => {
  const map = mapOf(everybody, width, height)
  for (const town of map.towns) {
    const loupe = loupeOf(map, town.list[Math.floor(town.list.length / 3)]!, width, height)!
    expect(loupe.town).toBe(town)
    expect(loupe.reach).toBeLessThanOrEqual(LENS_RADIUS)
    // The whole disc is in the pane, and the dot it is over is in its middle.
    expect(Math.min(loupe.x, loupe.y, width - loupe.x, height - loupe.y), town.name).toBeGreaterThanOrEqual(loupe.reach)
    expect(underLoupe(map.spots[town.list[Math.floor(town.list.length / 3)]!]!, loupe)).toMatchObject({ x: loupe.x, y: loupe.y })
    const open = town.list.flatMap((nth) => {
      const at = underLoupe(map.spots[nth]!, loupe)
      return at ? [{ nth, ...at }] : []
    })
    // Dozens of people, each large enough to point at, all on the disc.
    expect(open.length, town.name).toBeGreaterThan(30)
    for (const { nth, x, y, r } of open) {
      expect(r).toBeGreaterThan(4)
      expect(Math.hypot(x - loupe.x, y - loupe.y) + r).toBeLessThan(loupe.reach)
      if (Math.hypot(x - loupe.x, y - loupe.y) < 45) expect(pointAt(map, loupe, x + 3, y - 3)).toEqual({ nth, moves: false })
    }
    // Every point of the disc means somebody of this city.
    for (let turn = 0; turn < 6; turn += 0.3)
      expect(town.list).toContain(pointAt(map, loupe, loupe.x + Math.cos(turn) * (loupe.reach - 1), loupe.y + Math.sin(turn) * (loupe.reach - 1)).nth)
  }
})

test('outside the lens the pointer means the dot that stands there, and the lens goes to it', () => {
  const map = mapOf(everybody, 640, 420)
  const town = (name: string) => map.towns.find((one) => one.name === name)!
  const loupe = loupeOf(map, town('Muğla').list[0]!, 640, 420)!
  const ankara = town('Ankara')
  expect(pointAt(map, loupe, ankara.x, ankara.y)).toEqual({ nth: ankara.list[0], moves: true })
  expect(pointAt(map, null, 320, 5)).toEqual({ nth: -1, moves: true })
  // A city wider than the lens: near the rim the lens goes on in it.
  const istanbul = town('İstanbul')
  const over = loupeOf(map, istanbul.list[0]!, 640, 420)!
  const next = pointAt(map, over, over.x - 55, over.y)
  expect(next.moves).toBe(true)
  expect(istanbul.list).toContain(next.nth)
})

test('a city with few people gets a lens no larger than they need', () => {
  const map = mapOf([...from('Konya', 3), ...from('Ankara', 2)], 640, 420)
  const loupe = loupeOf(map, 0, 640, 420)!
  expect(loupe.town.list.map((nth) => underLoupe(map.spots[nth]!, loupe) !== null)).toEqual([true, true, true])
  expect(loupe.reach).toBeLessThan(40)
  expect(loupeOf(map, -1, 640, 420)).toBeNull()
})

test.each(PANES)('with 5,000 people in %i by %i an arrow goes its own way, to the nearest there, and out of every city', (width, height) => {
  const { spots, towns } = mapOf(everybody, width, height)
  const home = new Map(towns.flatMap((town) => town.list.map((nth) => [nth, town] as const)))
  for (const [key, [right, down]] of Object.entries(ARROWS))
    for (const town of towns) {
      let at = town.list[0]!
      for (let steps = 0; home.get(at) === town; steps++) {
        const to = walkTo(key, at, spots)!
        if (to === at) break
        const ahead = (to2: number) => (spots[to2]!.x - spots[at]!.x) * right + (spots[to2]!.y - spots[at]!.y) * down
        const far = (one: number) => Math.hypot(spots[one]!.x - spots[at]!.x, spots[one]!.y - spots[at]!.y)
        // More in the direction of the key than to its side.
        expect(ahead(to)).toBeGreaterThanOrEqual(far(to) * Math.SQRT1_2 - 1e-6)
        // Far from any coast that is the very next dot.
        if (town.name === 'Ankara' && steps === 0) expect(far(to)).toBeLessThan((spots[0]!.r / 0.34) * 1.5)
        at = to
      }
      // It stopped inside the city only when nobody else lies that way.
      if (home.get(at) === town) {
        const there = spots.filter((spot) => {
          const [dx, dy] = [spot.x - spots[at]!.x, spot.y - spots[at]!.y]
          const on = dx * right + dy * down
          return on > 0 && Math.abs(dx * down + dy * right) <= on
        })
        expect(there).toEqual([])
      }
    }
  const next = (from: string, key: string) => {
    let at = towns.find((town) => town.name === from)!.list[0]!
    while (home.get(at)!.name === from) at = walkTo(key, at, spots)!
    return home.get(at)!.name
  }
  expect(next('Ankara', 'ArrowRight')).toBe('Kayseri')
  expect(next('Trabzon', 'ArrowLeft')).toBe('Samsun')
  expect(next('Eskişehir', 'ArrowRight')).toBe('Ankara')
})
