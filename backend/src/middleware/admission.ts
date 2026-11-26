import type { Context, Next } from 'hono';
import type { AppEnv } from '../types/env';

/**
 * Waiting room / admission control.
 *
 * Caps how many API requests are processed at the same time. Extra requests
 * wait in a FIFO line (in memory, per process). If a request waits too long,
 * or the line itself is full, the client gets `503 server_busy` with a
 * `Retry-After` header and the frontend shows the waiting-room screen and
 * retries automatically.
 *
 * Tunables (env):
 *   ADMISSION_MAX_ACTIVE   concurrent requests processed       (default 40)
 *   ADMISSION_MAX_WAITING  requests allowed to wait in line    (default 300)
 *   ADMISSION_WAIT_MS      max time one request waits in line  (default 15000)
 */

type Waiter = { admit: () => void };

let active = 0;
const waiting: Waiter[] = [];
let config: { maxActive: number; maxWaiting: number; waitMs: number } | null = null;

function num(v: unknown, fallback: number): number {
  const n = Number(v);
  return Number.isFinite(n) && n > 0 ? n : fallback;
}

export function configureAdmission(env: Record<string, unknown> | undefined) {
  if (!config) {
    config = {
      maxActive: num(env?.ADMISSION_MAX_ACTIVE, 40),
      maxWaiting: num(env?.ADMISSION_MAX_WAITING, 300),
      waitMs: num(env?.ADMISSION_WAIT_MS, 15000),
    };
  }
  return config;
}

function release() {
  const next = waiting.shift();
  if (next) {
    // Hand the slot straight to the next waiter (active count unchanged).
    next.admit();
  } else {
    active = Math.max(0, active - 1);
  }
}

export function admissionStats() {
  const cfg = config ?? { maxActive: 40, maxWaiting: 300 };
  return { active, waiting: waiting.length, max_active: cfg.maxActive, max_waiting: cfg.maxWaiting };
}

function busy(c: Context<AppEnv>, waitMs: number) {
  // Rough estimate: each "batch" of maxActive requests takes ~1s.
  const cfg = config!;
  const retryAfter = Math.min(30, Math.max(2, Math.ceil(waiting.length / cfg.maxActive) + 1));
  c.header('Retry-After', String(retryAfter));
  c.header('Cache-Control', 'no-store');
  return c.json(
    {
      error: 'server_busy',
      queue_length: waiting.length,
      retry_after: retryAfter,
      waited_ms: waitMs,
    },
    503,
  );
}

export const admission = async (c: Context<AppEnv>, next: Next) => {
  if (c.req.method === 'OPTIONS') return next();

  const cfg = configureAdmission(c.env as unknown as Record<string, unknown>);

  if (active < cfg.maxActive) {
    active++;
    try {
      await next();
    } finally {
      release();
    }
    return;
  }

  if (waiting.length >= cfg.maxWaiting) {
    return busy(c, 0);
  }

  const started = Date.now();
  const admitted = await new Promise<boolean>((resolve) => {
    const waiter: Waiter = {
      admit: () => {
        clearTimeout(timer);
        resolve(true);
      },
    };
    const timer = setTimeout(() => {
      const idx = waiting.indexOf(waiter);
      if (idx !== -1) waiting.splice(idx, 1);
      resolve(false);
    }, cfg.waitMs);
    waiting.push(waiter);
  });

  if (!admitted) return busy(c, Date.now() - started);

  try {
    await next();
  } finally {
    release();
  }
};
