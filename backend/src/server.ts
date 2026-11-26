/**
 * Node.js entry point (Docker / Dokploy on a VPS).
 * The Cloudflare Worker entry (src/index.ts via wrangler) keeps working unchanged.
 */
import { serve } from '@hono/node-server';
import app from './index';
import { getSupabase } from './utils/supabase';
import { triggerDocumentGeneration } from './services/document';
import { configureDocQueue, enqueueJob } from './services/jobQueue';
import { configureAdmission } from './middleware/admission';

const env = process.env as unknown as Record<string, string>;

for (const key of ['SUPABASE_URL', 'SUPABASE_SERVICE_ROLE_KEY', 'JWT_SECRET']) {
  if (!env[key]) console.warn(`[startup] Missing env ${key}`);
}

// Node has no Worker ExecutionContext: background promises just run in-process.
const executionCtx = {
  waitUntil(p: Promise<unknown>) {
    p.catch((err) => console.error('[waitUntil] background task failed:', err));
  },
  passThroughOnException() {},
  props: {},
};

const port = Number(env.PORT) || 3001;

const server = serve({
  fetch: (req) => app.fetch(req, env, executionCtx as any),
  port,
  hostname: '0.0.0.0',
});

console.log(`[startup] CertiFlow backend listening on :${port}`);

configureDocQueue(env);
configureAdmission(env);

// Re-queue documents that were waiting when the container last stopped.
async function recoverPendingDocuments() {
  if (env.RECOVER_PENDING_ON_START === 'false') return;
  if (!env.SUPABASE_URL || !env.SUPABASE_SERVICE_ROLE_KEY) return;
  try {
    const supabase = getSupabase(env.SUPABASE_URL, env.SUPABASE_SERVICE_ROLE_KEY);
    const since = new Date(Date.now() - 2 * 24 * 60 * 60 * 1000).toISOString();
    const { data, error } = await supabase
      .from('DocumentRequest')
      .select('id')
      .eq('status', 'PENDING')
      .is('file_url', null)
      .gte('created_at', since)
      .order('created_at', { ascending: true });
    if (error) throw error;
    for (const row of data ?? []) {
      enqueueJob(row.id, () => triggerDocumentGeneration(row.id, env)).catch(() => {});
    }
    if (data?.length) console.log(`[startup] Re-queued ${data.length} pending document(s)`);
  } catch (err) {
    console.error('[startup] Pending document recovery failed:', err);
  }
}
recoverPendingDocuments();

// Graceful shutdown so Dokploy redeploys don't cut requests mid-flight.
function shutdown(signal: string) {
  console.log(`[shutdown] ${signal} received, closing server`);
  server.close(() => process.exit(0));
  setTimeout(() => process.exit(0), 10_000).unref();
}
process.on('SIGTERM', () => shutdown('SIGTERM'));
process.on('SIGINT', () => shutdown('SIGINT'));
