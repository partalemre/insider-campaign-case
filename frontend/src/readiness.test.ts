import { expect, test } from 'vitest'
import { askReadiness } from './readiness'

// A stand-in for fetch that answers with the given status code.
const answering = (status: number) => async () => new Response(null, { status })

test('a 200 from /readyz means ready', async () => {
  expect(await askReadiness(answering(200))).toBe('ready')
})

test('a 503 means the server cannot reach the database', async () => {
  expect(await askReadiness(answering(503))).toBe('database-unreachable')
})

test('a 503 that says "starting" means the server is still preparing', async () => {
  const starting = async () => new Response('{"status":"starting"}', { status: 503 })
  expect(await askReadiness(starting)).toBe('starting')
})

test('a 503 that says anything else is the unreachable database', async () => {
  const unreachable = async () => new Response('{"status":"database unreachable"}', { status: 503 })
  expect(await askReadiness(unreachable)).toBe('database-unreachable')
})

test('"starting" on any other status is not believed', async () => {
  const odd = async () => new Response('{"status":"starting"}', { status: 500 })
  expect(await askReadiness(odd)).toBe('no-answer')
})

test('any other answer is not taken as ready', async () => {
  expect(await askReadiness(answering(500))).toBe('no-answer')
  expect(await askReadiness(answering(204))).toBe('no-answer')
})

test('a request that fails is "no answer", never ready', async () => {
  const failing = async (): Promise<Response> => {
    throw new TypeError('network down')
  }
  expect(await askReadiness(failing)).toBe('no-answer')
})

test('it asks /readyz', async () => {
  let asked = ''
  await askReadiness(async (input) => {
    asked = String(input)
    return new Response(null, { status: 200 })
  })
  expect(asked).toBe('/readyz')
})

test('it passes on which build of the page the server has', async () => {
  const heard: (string | null)[] = []
  const saying = async () => new Response(null, { status: 200, headers: { 'X-Page-Build': 'abc' } })
  await askReadiness(saying, (build) => heard.push(build))
  await askReadiness(answering(200), (build) => heard.push(build))
  expect(heard).toEqual(['abc', null])
})

test('a server that never answers becomes "no answer" within 4 seconds', async () => {
  // Like the real fetch, this stand-in ends only when its signal aborts.
  // Without a signal it waits forever, and so would the page.
  const neverAnswering = (_input: RequestInfo | URL, init?: RequestInit) =>
    new Promise<Response>((_resolve, reject) => {
      init?.signal?.addEventListener('abort', () => reject(init.signal?.reason))
    })

  const started = Date.now()
  expect(await askReadiness(neverAnswering)).toBe('no-answer')
  // 4 seconds is written here and not taken from the code, so a longer wait
  // in the code cannot loosen this test.
  expect(Date.now() - started).toBeLessThan(4000)
}, 6000)
