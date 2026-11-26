import { useEffect, useState } from 'react';
import { waitingRoom, type WaitingState } from '../lib/waitingRoom';
import { MarriottLogo } from './MarriottLogo';

/**
 * Full-screen waiting room shown while the server is at capacity.
 * Requests retry on their own; the user just keeps this tab open.
 */
export default function WaitingRoom() {
  const [state, setState] = useState<WaitingState>(waitingRoom.get());
  const [now, setNow] = useState(Date.now());

  useEffect(() => waitingRoom.subscribe(setState), []);

  useEffect(() => {
    if (state.waiting === 0) return;
    const id = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(id);
  }, [state.waiting]);

  if (state.waiting === 0) return null;

  const secs = state.retryAt ? Math.max(0, Math.ceil((state.retryAt - now) / 1000)) : 0;
  const ahead = state.queueLength;

  return (
    <div
      role="alertdialog"
      aria-modal="true"
      aria-live="polite"
      aria-labelledby="waiting-room-title"
      className="fixed inset-0 z-[100] flex items-center justify-center bg-paper/95 backdrop-blur-sm px-4"
    >
      <div className="w-full max-w-md bg-sheet border border-rule shadow-overlay">
        <div className="h-1 bg-red" />
        <div className="px-6 py-8 sm:px-8 text-center">
          <div className="flex justify-center mb-6">
            <MarriottLogo />
          </div>

          <div className="relative mx-auto mb-6 h-14 w-14" aria-hidden="true">
            <span className="absolute inset-0 rounded-full border-2 border-rule" />
            <span className="absolute inset-0 rounded-full border-2 border-red border-t-transparent animate-spin" />
          </div>

          <h2 id="waiting-room-title" className="text-lg font-semibold text-ink">
            ขณะนี้มีผู้ใช้งานจำนวนมาก
          </h2>
          <p className="text-sm text-ink-soft mt-1">Many people are using CertiFlow right now</p>

          <div className="mt-6 grid grid-cols-2 border border-rule">
            <div className="px-3 py-4 border-r border-rule">
              <p className="text-[0.6875rem] font-semibold uppercase tracking-[0.08em] text-ink-soft">
                คิวก่อนหน้า · Ahead
              </p>
              <p className="mt-1 text-2xl font-bold tabular-nums text-ink">{ahead > 0 ? ahead : '—'}</p>
            </div>
            <div className="px-3 py-4">
              <p className="text-[0.6875rem] font-semibold uppercase tracking-[0.08em] text-ink-soft">
                ลองใหม่ใน · Retry in
              </p>
              <p className="mt-1 text-2xl font-bold tabular-nums text-red">{secs}s</p>
            </div>
          </div>

          <p className="mt-6 text-sm text-ink leading-relaxed">
            กรุณาอย่าปิดหรือรีเฟรชหน้านี้ ระบบจะดำเนินการต่อให้อัตโนมัติ
          </p>
          <p className="text-xs text-ink-soft mt-1">
            Please keep this page open — we'll continue automatically. Refreshing puts you at the back of the line.
          </p>
        </div>
      </div>
    </div>
  );
}
