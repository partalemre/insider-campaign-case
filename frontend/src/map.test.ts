import { expect, test } from 'vitest'
import { mapOf, nameOf, namesOf, NOWHERE, PROVINCES, spotAt, walkTo, type MapView } from './map'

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

test.each(PANES)('5,000 people in %i by %i: a dot for each, on land, none over another', (width, height) => {
  const map = mapOf(everybody, width, height)
  expect(map.spots).toHaveLength(5000)
  // Every person is in exactly one province, their own.
  expect(map.towns.flatMap((town) => town.list).sort((a, b) => a - b)).toEqual(everybody.map((_person, i) => i))
  for (const town of map.towns) for (const i of town.list) expect(everybody[i]!.city).toBe(town.name)
  expect(map.spots.filter((spot) => !onLand(map.outline, spot))).toEqual([])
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
