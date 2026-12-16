// Poll session-owned tasks without overlapping requests. A fresh page observes
// retained tasks again so results can be recovered after a reload.
export function createTaskPoller({ load, loadResult = async (task) => task, onScheduled, onResult, onError = () => {},
  setTimer = setTimeout, clearTimer = clearTimeout, interval = 4000 }) {
  const announced = new Set();
  const delivered = new Set();
  let active = false;
  let inFlight = false;
  let timer = null;
  let failed = false;

  function observe(task) {
    if (!task || typeof task.id !== 'string' || typeof task.due !== 'string') return;
    if (!announced.has(task.id)) {
      announced.add(task.id);
      onScheduled(task);
    }
  }

  async function deliver(task) {
    if ((task.state !== 'Completed' && task.state !== 'Failed') || delivered.has(task.id)) return;
    const result = await loadResult(task);
    if (!active) return;
    if (!result || result.id !== task.id || result.state !== task.state) throw new Error('Invalid task result.');
    onResult(result);
    delivered.add(task.id);
  }

  async function poll() {
    if (!active || inFlight) return;
    timer = null;
    inFlight = true;
    try {
      const tasks = await load();
      if (active) {
        for (const task of tasks || []) {
          if (!active) break;
          observe(task);
          await deliver(task);
        }
        failed = false;
      }
    } catch (err) {
      if (active && !failed) onError(err);
      failed = true;
    } finally {
      inFlight = false;
      if (active) timer = setTimer(poll, interval);
    }
  }
  function start() {
    if (active) return;
    active = true;
    void poll();
  }
  function stop() {
    active = false;
    if (timer !== null) clearTimer(timer);
    timer = null;
  }
  return { observe, start, stop };
}

export function taskResultText(task) {
  if (task.state === 'Completed') return `Cluster report · ${task.id}\n${task.report || 'Report unavailable.'}`;
  if (task.state !== 'Failed') return '';
  const reason = task.failure === 'persistence' ? 'X-Ray persistence failed' : 'Execution failed';
  return `Cluster report · ${task.id}\n${reason}${task.error ? ': ' + task.error : '.'}` +
    (task.report ? `\n\nRetained report (not saved to X-Ray):\n${task.report}` : '');
}
