import axios, { AxiosError, type InternalAxiosRequestConfig } from 'axios';
import { waitingRoom } from './waitingRoom';

/**
 * Backend URL.
 * - Dokploy / Docker: build with VITE_API_URL="" so calls go to the same origin
 *   and nginx proxies /api to the backend container.
 * - Unset: falls back to the Cloudflare Worker deployment.
 */
const envUrl = import.meta.env.VITE_API_URL as string | undefined;
const BACKEND_URL = envUrl !== undefined ? envUrl : 'https://certiflow-backend.certiflow.workers.dev';

const api = axios.create({
  baseURL: BACKEND_URL,
  withCredentials: true,
});

// ---- Waiting room: auto-retry when the server is at capacity ----
const MAX_WAIT_MS = 10 * 60 * 1000; // give up after 10 minutes in line

type RetryConfig = InternalAxiosRequestConfig & { _waitStart?: number; _inWaitingRoom?: boolean };

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function isBusy(error: AxiosError<any>): boolean {
  const status = error.response?.status;
  if (status === 503 && error.response?.data?.error === 'server_busy') return true;
  // Gateway errors while the backend restarts: only safe to retry reads.
  const method = (error.config?.method ?? 'get').toLowerCase();
  return (status === 502 || status === 504) && method === 'get';
}

async function waitAndRetry(error: AxiosError<any>) {
  const config = error.config as RetryConfig;
  const now = Date.now();
  config._waitStart ??= now;
  if (now - config._waitStart > MAX_WAIT_MS) {
    if (config._inWaitingRoom) waitingRoom.leave();
    return Promise.reject(error);
  }
  if (!config._inWaitingRoom) {
    config._inWaitingRoom = true;
    waitingRoom.enter();
  }

  const headerSecs = Number(error.response?.headers?.['retry-after']);
  const secs = Number.isFinite(headerSecs) && headerSecs > 0 ? headerSecs : 3;
  // Jitter so 200 clients don't all retry on the same tick.
  const delay = secs * 1000 + Math.random() * 1500;
  waitingRoom.update(error.response?.data?.queue_length ?? 0, Date.now() + delay);
  await sleep(delay);
  return api.request(config);
}

api.interceptors.response.use(
  (response) => {
    const config = response.config as RetryConfig;
    if (config._inWaitingRoom) {
      config._inWaitingRoom = false;
      waitingRoom.leave();
    }
    return response;
  },
  (error: AxiosError<any>) => {
    if (error.config && isBusy(error)) return waitAndRetry(error);

    const config = error.config as RetryConfig | undefined;
    if (config?._inWaitingRoom) {
      config._inWaitingRoom = false;
      waitingRoom.leave();
    }

    // Auto-redirect to login when token is expired or invalid
    if (error.response?.status === 403 || error.response?.status === 401) {
      const errorMsg = error.response?.data?.error ?? '';
      const isTokenError =
        errorMsg.includes('Invalid or expired token') ||
        errorMsg.includes('Access denied') ||
        errorMsg.includes('No token provided');

      if (isTokenError) {
        localStorage.removeItem('user');
        localStorage.removeItem('token');
        window.location.href = '/login';
        return new Promise(() => {}); // suppress further error handling
      }
    }
    return Promise.reject(error);
  }
);

export default api;
