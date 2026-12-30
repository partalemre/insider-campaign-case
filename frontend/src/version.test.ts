import { expect, test } from 'vitest'
import { mustReload, type Field } from './version'

const field = (is: Partial<Field>): Field => ({ text: '', readOnly: false, inUse: false, ...is })

test('a tab reloads when the server has another build, and only then', () => {
  expect(mustReload('old', 'new', [])).toBe(true)
  expect(mustReload('same', 'same', [])).toBe(false)
})

test('a build that is not known is no reason to reload', () => {
  expect(mustReload('old', null, [])).toBe(false)
  expect(mustReload('old', '', [])).toBe(false)
  expect(mustReload('', 'new', [])).toBe(false)
})

test('a text field that is in use or has text in it holds the reload back until it is over', () => {
  expect(mustReload('old', 'new', [field({ text: 'Hafta sonu' })])).toBe(false)
  expect(mustReload('old', 'new', [field({ inUse: true })])).toBe(false)
  // One of several is enough.
  expect(mustReload('old', 'new', [field({}), field({ text: 'x' })])).toBe(false)
  expect(mustReload('old', 'new', [field({}), field({})])).toBe(true)
})

test('a field that cannot be written in holds nothing back', () => {
  expect(mustReload('old', 'new', [field({ text: 'the brief of a campaign that was sent', readOnly: true })])).toBe(true)
})
