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
