import { writable } from 'svelte/store'

const defaultToastDurationMs = 5000

/**
 * At most this many toasts are on screen at once. The banner is top-centre
 * over the account grid, so an unbounded stack would walk down over the
 * cards (and a modal's header); extra toasts queue and are promoted in
 * order as visible ones expire or are dismissed.
 */
export const MAX_VISIBLE_TOASTS = 3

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
  const key = contentKey({ type: input.type, title, message })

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
    type: input.type,
    title,
    message,
    count: 1,
    durationMs,
  }
  if (visible.length < MAX_VISIBLE_TOASTS) {
    visible = [...visible, item]
    scheduleRemoval(item.id, durationMs)
    publish()
  } else {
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
