import { useSyncExternalStore } from 'react'
import { apiFetch } from '@weft/web'

// What GET /api/tour answers: where the user is in the tour.
export interface TourState {
  step: string
  dismissed: boolean
  // The current lesson's copy and suggested command; empty outside the shell lessons.
  prompt?: string
  action?: string
  // True between finishing the tour and dismissing the banner.
  pending_graduation: boolean
}

// The tour's state is one thing for the whole page, so it lives outside React: the
// overlay, the welcome modal, the banner and the shell's input hook all read it.
let current: TourState | null = null
const listeners = new Set<() => void>()

function publish(next: TourState | null) {
  current = next
  listeners.forEach(l => l())
}

// refreshTour reads the state from the server. A failure leaves the last state, so
// a hiccup never makes the overlay vanish.
export async function refreshTour(): Promise<void> {
  try {
    publish(await apiFetch<TourState>('/api/tour'))
  } catch (e) {
    console.error('tour state:', e)
  }
}

export function useTourState(): TourState | null {
  return useSyncExternalStore(
    l => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => current,
  )
}

// advanceTour moves the tour past expected, then re-reads it.
export async function advanceTour(expected: string): Promise<void> {
  await apiFetch('/api/tour/advance', { method: 'POST', body: JSON.stringify({ step: expected }) })
  await refreshTour()
}

export async function dismissTour(): Promise<void> {
  await apiFetch('/api/tour/dismiss', { method: 'POST' })
  await refreshTour()
}

export async function dismissGraduation(): Promise<void> {
  await apiFetch('/api/tour/graduation-seen', { method: 'POST' })
  await refreshTour()
}

// The shell's bridge announces each finished line as this window event, whether or
// not it moved the tour; read the state again.
if (typeof window !== 'undefined') {
  window.addEventListener('tour-advance', () => void refreshTour())
}
