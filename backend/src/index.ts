import { Hono } from 'hono';
import { cors } from 'hono/cors';
import { secureHeaders } from 'hono/secure-headers';
import { logger } from 'hono/logger';

import authRoutes from './routes/auth';
import employeeRoutes from './routes/employee';
import adminRoutes from './routes/admin';

import { errorHandler } from './middleware/errorHandler';
import { admission, admissionStats } from './middleware/admission';
import { configureDocQueue, docQueueStats } from './services/jobQueue';
import { AppEnv } from './types/env';

const app = new Hono<AppEnv>();

// Middlewares
app.use('*', logger());
app.use('*', secureHeaders());

app.use('*', async (c, next) => {
  const allowedOrigins = (c.env.FRONTEND_URL || 'http://localhost:5173')
    .split(',')
    .map((o) => o.trim())
    .filter(Boolean);

  const corsMiddleware = cors({
    origin: allowedOrigins,
    credentials: true,
  });
  
  return corsMiddleware(c, next);
});

// Waiting room: cap concurrent API work, queue the overflow.
let queueConfigured = false;
app.use('/api/*', async (c, next) => {
  if (!queueConfigured) {
    configureDocQueue(c.env as unknown as Record<string, unknown>);
    queueConfigured = true;
  }
  return admission(c, next);
});

// Routes
app.route('/api/auth', authRoutes);
app.route('/api/employee', employeeRoutes);
app.route('/api/admin', adminRoutes);

// Health check
app.get('/health', (c) => {
  return c.json({
    status: 'ok',
    service: 'certiflow-backend',
    timestamp: new Date().toISOString(),
    admission: admissionStats(),
    doc_queue: docQueueStats(),
  });
});


// Error Handling
app.onError(errorHandler);

export default app;
