/**
 * Tiny global store for the waiting-room overlay.
 * api.ts reports when requests are held back by `503 server_busy`;
 * <WaitingRoom /> subscribes and renders while any request is waiting.
 */
export type WaitingState = {
  waiting: number;        // requests currently held in the waiting room
  queueLength: number;    // people ahead (last value from server)
  retryAt: number | null; // epoch ms of next automatic retry
};

let state: WaitingState = { waiting: 0, queueLength: 0, retryAt: null };
const listeners = new Set<(s: WaitingState) => void>();

function emit(patch: Partial<WaitingState>) {
  state = { ...state, ...patch };
  listeners.forEach((l) => l(state));
}

export const waitingRoom = {
  get: () => state,
  subscribe(fn: (s: WaitingState) => void) {
    listeners.add(fn);
    return () => { listeners.delete(fn); };
  },
  enter() { emit({ waiting: state.waiting + 1 }); },
  leave() {
    const waiting = Math.max(0, state.waiting - 1);
    emit(waiting === 0 ? { waiting, queueLength: 0, retryAt: null } : { waiting });
  },
  update(queueLength: number, retryAt: number) { emit({ queueLength, retryAt }); },
};
