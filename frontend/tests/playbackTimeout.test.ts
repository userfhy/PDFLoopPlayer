import assert from 'node:assert/strict'
import test from 'node:test'
import { withPlaybackTimeout } from '../src/playbackTimeout.ts'

void test('returns the work result and does not cancel completed work', async () => {
  let cancelled = false
  const result = await withPlaybackTimeout(Promise.resolve('frame'), 10, () => 'timeout', () => { cancelled = true })
  await new Promise(resolve => setTimeout(resolve, 20))
  assert.equal(result, 'frame')
  assert.equal(cancelled, false)
})

void test('rejects a stalled frame and cancels its render task', async () => {
  let cancelled = false
  const stalled = new Promise<never>(() => {})
  await assert.rejects(withPlaybackTimeout(stalled, 10, () => 'Rendering timed out', () => { cancelled = true }), /Rendering timed out/)
  assert.equal(cancelled, true)
})

void test('preserves the original error if work fails before the timeout', async () => {
  const failure = new Error('invalid PDF')
  await assert.rejects(withPlaybackTimeout(Promise.reject(failure), 10, () => 'timeout'), failure)
})
