import { writable } from 'svelte/store'

const defaultToastDurationMs = 5000

/**
 * At most this many toasts are on screen at once. The banner is top-centre
 * over the account grid, so an unbounded stack would walk down over the
 * cards (and a modal's header); extra toasts queue and are promoted in
 * order as visible ones expire or are dismissed.
 */
export const MAX_VISIBLE_TOASTS = 3

/**
 * Queued toasts are bounded too: a burst (a failing background sweep, a
 * script spamming window.notification) otherwise queued without limit and
 * then replayed for minutes after the fact. Oldest queued goes first, except
 * that an incoming error/warning evicts the oldest info/success instead of
 * an older error.
 */
export const MAX_PENDING_TOASTS = 6

export type ToastInput = {
  type: string
  title?: string
  message: string
  duration?: number
}

type ToastItem = {
  id: string
  type: string
  title: string
  message: string
  count: number
  durationMs: number
}

const store = writable<ToastItem[]>([])

let visible: ToastItem[] = []
let pending: ToastItem[] = []

/**
 * Startup hold: the backend can emit its startup toast before the Toast
 * component mounts, and a toast pushed then would also burn its display
 * timer behind the boot sequence. While held, pushes queue (timers start on
 * promotion, as with any queued toast); the component releases the hold when
 * it mounts. Default is released so tests and late pushes behave normally.
 */
let heldForStartup = false

/**
 * App-lock hold: a toast pushed (or already showing) while the lock screen
 * is up would burn its timer unseen underneath it, and showing it over the
 * lock would leak account names to whoever is looking at the locked app.
 * While held, visible toasts are re-queued with their timers cleared and
 * new pushes queue; unlocking promotes them with their full duration.
 */
let heldForLock = false

function toastsHeld(): boolean {
  return heldForStartup || heldForLock
}

export function setToastsHeldForLock(held: boolean): void {
  if (heldForLock === held) return
  heldForLock = held
  if (held) {
    for (const t of visible) clearTimer(t.id)
    pending = [...visible, ...pending]
    visible = []
    publish()
    return
  }
  promotePending()
  publish()
}

export function holdToastsUntilReady(): void {
  heldForStartup = true
}

export function markToastsReady(): void {
  if (!heldForStartup) return
  heldForStartup = false
  promotePending()
  publish()
}

const timers = new Map<string, ReturnType<typeof setTimeout>>()

function contentKey(t: { type: string; title: string; message: string }): string {
  return `${t.type}\u0000${t.title}\u0000${t.message}`
}

function resolvedDurationMs(input: ToastInput): number {
  const d = input.duration
  if (d !== undefined && d > 0) {
    return d
  }
  return defaultToastDurationMs
}

function publish(): void {
  store.set(visible)
}

function scheduleRemoval(id: string, ms: number): void {
  const prev = timers.get(id)
  if (prev !== undefined) {
    clearTimeout(prev)
  }
  timers.set(
    id,
    setTimeout(() => {
      // A toast must not expire unseen while the window is hidden; it
      // waits, in short hops, until it can actually be read.
      if (typeof document !== "undefined" && document.hidden) {
        scheduleRemoval(id, 1000)
        return
      }
      // Expiring under the user's focus/pointer drops focus to <body>
      // (outside a modal trap) and yanks the text being read; wait in
      // short hops until it is neither focused nor hovered.
      if (typeof document !== "undefined") {
        const el = document.querySelector(`[data-toast-id="${id}"]`)
        if (el && (el.contains(document.activeElement) || el.matches(":hover"))) {
          scheduleRemoval(id, 1000)
          return
        }
      }
      timers.delete(id)
      popOneOccurrence(id)
    }, ms)
  )
}

function clearTimer(id: string): void {
  const prev = timers.get(id)
  if (prev !== undefined) {
    clearTimeout(prev)
    timers.delete(id)
  }
}

/** Fills free visible slots from the queue, starting each promoted toast's timer. */
function promotePending(): void {
  if (toastsHeld()) return
  while (visible.length < MAX_VISIBLE_TOASTS && pending.length > 0) {
    const next = pending[0]
    pending = pending.slice(1)
    visible = [...visible, next]
    scheduleRemoval(next.id, next.durationMs)
  }
}

/** Drops one merged occurrence (count) or removes the toast row when count is 1. */
function popOneOccurrence(id: string): void {
  const idx = visible.findIndex((t) => t.id === id)
  if (idx >= 0) {
    const cur = visible[idx]
    if (cur.count > 1) {
      const next = visible.slice()
      next[idx] = { ...cur, count: cur.count - 1 }
      visible = next
      scheduleRemoval(id, cur.durationMs)
    } else {
      clearTimer(id)
      visible = visible.filter((t) => t.id !== id)
      promotePending()
    }
    publish()
    return
  }
  const pendingIdx = pending.findIndex((t) => t.id === id)
  if (pendingIdx >= 0) {
    const cur = pending[pendingIdx]
    if (cur.count > 1) {
      const next = pending.slice()
      next[pendingIdx] = { ...cur, count: cur.count - 1 }
      pending = next
    } else {
      pending = pending.filter((t) => t.id !== id)
    }
  }
}

/**
 * Show or merge a toast (same type + title + message refreshes the timer and increments count).
 * Beyond MAX_VISIBLE_TOASTS visible rows, new toasts queue in order.
 *
 * Returns the row's id, the merged row's id when this call merged into one, so a
 * caller can dismiss it as soon as the work it announced finishes.
 */
export function pushToast(input: ToastInput): string {
  const durationMs = resolvedDurationMs(input)
  const title = (input.title ?? '').trim()
  const message = (input.message ?? '').trim()
  // Backend/window payloads are not case-consistent ("Error" vs "error"):
  // eviction and de-duplication compared the raw string, so a capitalised
  // error could be evicted as info and duplicates failed to merge.
  const type = input.type.trim().toLowerCase()
  const key = contentKey({ type, title, message })

  const visibleIdx = visible.findIndex((t) => contentKey(t) === key)
  if (visibleIdx >= 0) {
    const cur = visible[visibleIdx]
    const next = visible.slice()
    next[visibleIdx] = { ...cur, count: cur.count + 1, durationMs }
    visible = next
    scheduleRemoval(cur.id, durationMs)
    publish()
    return cur.id
  }
  const pendingIdx = pending.findIndex((t) => contentKey(t) === key)
  if (pendingIdx >= 0) {
    const cur = pending[pendingIdx]
    const next = pending.slice()
    next[pendingIdx] = { ...cur, count: cur.count + 1, durationMs }
    pending = next
    return cur.id
  }

  const item: ToastItem = {
    id: crypto.randomUUID(),
    type,
    title,
    message,
    count: 1,
    durationMs,
  }
  if (!toastsHeld() && visible.length < MAX_VISIBLE_TOASTS) {
    visible = [...visible, item]
    scheduleRemoval(item.id, durationMs)
    publish()
  } else {
    if (pending.length >= MAX_PENDING_TOASTS) {
      // Evict the oldest info/success; errors are only evicted by a newer
      // error/warning when nothing lesser is queued. An info toast arriving
      // at a queue full of errors is dropped instead.
      const evictIdx = pending.findIndex(
        (t) => t.type !== "error" && t.type !== "warning",
      )
      if (evictIdx >= 0) {
        pending = pending.filter((_, i) => i !== evictIdx)
      } else if (item.type === "error" || item.type === "warning") {
        pending = pending.slice(1)
      } else {
        return item.id
      }
    }
    pending = [...pending, item]
  }
  return item.id
}

/**
 * Dismiss one occurrence: merged toasts (count > 1) decrement; otherwise the
 * row is removed and the next queued toast is promoted. Dismissing a queued
 * toast removes it from the queue.
 */
export function dismissToastById(id: string): void {
  popOneOccurrence(id)
}

export const toastStore = { subscribe: store.subscribe }
