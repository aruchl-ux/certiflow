/**
 * In-process document generation queue.
 *
 * PDF generation is CPU heavy (pdf-lib + font embedding). When many employees
 * submit at once we run at most DOC_CONCURRENCY jobs together and keep the
 * rest in a FIFO line, so the API stays responsive. Employees see their
 * position via `queue_position` on GET /api/employee/requests.
 *
 * Single-process only: run ONE backend replica (state lives in memory).
 * Jobs lost on restart are re-queued on boot (see server.ts recovery).
 */

type Job = {
  id: string;
  run: () => Promise<void>;
  done: Promise<void>;
  resolve: () => void;
  reject: (err: unknown) => void;
};

const queued: Job[] = [];
const running = new Map<string, Job>();
let concurrency = 2;

export function configureDocQueue(env: Record<string, unknown> | undefined) {
  const n = Number(env?.DOC_CONCURRENCY);
  if (Number.isFinite(n) && n > 0) concurrency = Math.floor(n);
}

function pump() {
  while (running.size < concurrency && queued.length > 0) {
    const job = queued.shift()!;
    running.set(job.id, job);
    job
      .run()
      .then(job.resolve, job.reject)
      .finally(() => {
        running.delete(job.id);
        pump();
      });
  }
}

/** Queue a job by id. Re-queuing an id already queued/running returns the same promise. */
export function enqueueJob(id: string, run: () => Promise<void>): Promise<void> {
  const existing = running.get(id) ?? queued.find((j) => j.id === id);
  if (existing) return existing.done;

  let resolve!: () => void;
  let reject!: (err: unknown) => void;
  const done = new Promise<void>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  queued.push({ id, run, done, resolve, reject });
  pump();
  return done;
}

/** 0 = generating now, 1..n = place in line, null = not in queue. */
export function getQueuePosition(id: string): number | null {
  if (running.has(id)) return 0;
  const idx = queued.findIndex((j) => j.id === id);
  return idx === -1 ? null : idx + 1;
}

export function docQueueStats() {
  return { running: running.size, queued: queued.length, concurrency };
}
