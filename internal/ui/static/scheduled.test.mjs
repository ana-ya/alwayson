import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createTaskPoller, taskResultText } from './scheduled.js';

const task = { id: 'abc', due: '2026-12-16T12:00:00Z', state: 'Completed' };
const flush = () => new Promise((resolve) => setImmediate(resolve));
function harness(load, loadResult) {
  let timer;
  const scheduled = [], results = [], errors = [];
  const poller = createTaskPoller({
    load, loadResult,
    onScheduled: (t) => scheduled.push(t.id),
    onResult: (t) => results.push(t),
    onError: (e) => errors.push(e),
    setTimer: (fn, delay) => { assert.equal(delay, 4000); timer = fn; return 1; },
    clearTimer: () => { timer = null; },
  });
  return { poller, scheduled, results, errors, tick: async () => {
    const fn = timer; timer = null; assert.ok(fn); await fn();
  } };
}

test('acknowledges and delivers once, including after reload', async () => {
  let reads = 0;
  const h = harness(async () => [task], async () => { reads++; return { ...task, report: '<script>data</script>' }; });
  h.poller.observe({ ...task, state: 'Pending' });
  h.poller.start(); await flush();
  await h.tick(); await h.tick();
  assert.deepEqual(h.scheduled, ['abc']);
  assert.equal(h.results.length, 1);
  assert.equal(reads, 1);
  assert.match(taskResultText(h.results[0]), /<script>data<\/script>/);
  h.poller.stop();
  const reload = harness(async () => [task], async () => h.results[0]);
  reload.poller.start(); await flush();
  assert.equal(reload.results.length, 1);
  reload.poller.stop();
});

test('reports execution and persistence failures and retries failed result retrieval', async () => {
  assert.match(taskResultText({ ...task, state: 'Failed', failure: 'execution' }), /Execution failed/);
  const failed = { ...task, state: 'Failed', failure: 'persistence', report: 'retained' };
  assert.match(taskResultText(failed), /X-Ray persistence failed/);
  assert.match(taskResultText(failed), /retained/);
  let attempts = 0;
  const h = harness(async () => [failed], async () => {
    if (++attempts === 1) throw new Error('offline');
    return failed;
  });
  h.poller.start(); await flush();
  assert.equal(h.results.length, 0);
  await h.tick();
  assert.equal(h.results.length, 1);
  h.poller.stop();
});

test('does not overlap polling on visibility changes', async () => {
  let resolve, calls = 0;
  const h = harness(() => { calls++; return new Promise((r) => { resolve = r; }); });
  h.poller.start();
  h.poller.stop();
  h.poller.start();
  h.poller.start();
  assert.equal(calls, 1);
  resolve([]); await flush();
  assert.equal(calls, 1);
  h.poller.stop();
});
