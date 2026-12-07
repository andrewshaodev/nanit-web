import { useCallback, useEffect, useState } from 'react'
import type { Baby } from '@/types/api'

// Per-browser dashboard layout: the order cameras are shown in, and which
// ones are collapsed to their header. Cameras are identified by baby uid. The
// Sound + Light card is one more item in the same list, under SPEAKER_ID;
// speakerAt is its place among everything shown (after the cameras until it
// is moved).
interface CameraLayout {
  order: string[]
  collapsed: string[]
  speakerAt?: number
}

export const SPEAKER_ID = 'speaker'

const STORAGE_KEY = 'cameraLayout'
const CHANGED_EVENT = 'cameraLayoutChanged'

function load(): CameraLayout {
  try {
    const parsed = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? '{}')
    return {
      order: Array.isArray(parsed.order) ? parsed.order.filter((uid: unknown) => typeof uid === 'string') : [],
      collapsed: Array.isArray(parsed.collapsed) ? parsed.collapsed.filter((uid: unknown) => typeof uid === 'string') : [],
      speakerAt: Number.isInteger(parsed.speakerAt) && parsed.speakerAt >= 0 ? parsed.speakerAt : undefined,
    }
  } catch {
    // Private windows and blocked storage throw; fall back to Nanit's order
    return { order: [], collapsed: [] }
  }
}

function save(layout: CameraLayout) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(layout))
  } catch {
    // Not persisted, but the layout still applies until the page reloads
  }
  window.dispatchEvent(new CustomEvent(CHANGED_EVENT, { detail: layout }))
}

// Whether a camera is on and reachable: connected through Nanit, not in
// standby, and sending video or readings. A camera that's powered off still
// shows as connected, as the connection is to Nanit's servers.
export function isWorking(baby: Baby): boolean {
  return baby.websocket_alive && !baby.standby && (baby.stream_state === 2 || (baby.is_night ?? null) !== null)
}

export function useCameraLayout() {
  const [layout, setLayout] = useState<CameraLayout>(load)

  // Stay in sync with other tabs, and with other components in this one
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === STORAGE_KEY) setLayout(load())
    }
    const onChanged = (e: Event) => setLayout((e as CustomEvent<CameraLayout>).detail)

    window.addEventListener('storage', onStorage)
    window.addEventListener(CHANGED_EVENT, onChanged)
    return () => {
      window.removeEventListener('storage', onStorage)
      window.removeEventListener(CHANGED_EVENT, onChanged)
    }
  }, [])

  const update = useCallback((next: CameraLayout) => {
    setLayout(next)
    save(next)
  }, [])

  // Working cameras before ones that are off. Within each, the saved order
  // first; cameras not in it yet (new ones) follow in Nanit's order.
  const sortBabies = useCallback((babies: Baby[]): Baby[] => {
    const rank = (uid: string) => {
      const i = layout.order.indexOf(uid)
      return i === -1 ? Number.MAX_SAFE_INTEGER : i
    }
    return babies
      .map((baby, nanitIndex) => ({ baby, nanitIndex, off: Number(!isWorking(baby)) }))
      .toSorted((a, b) => a.off - b.off || rank(a.baby.uid) - rank(b.baby.uid) || a.nanitIndex - b.nanitIndex)
      .map(({ baby }) => baby)
  }, [layout.order])

  // Everything on the dashboard, in the order shown: the cameras as sortBabies
  // has them, and the Sound + Light where it was put
  const arrange = useCallback((babies: Baby[], withSpeaker: boolean): string[] => {
    const ids = sortBabies(babies).map((baby) => baby.uid)
    if (withSpeaker) {
      const at = Math.min(layout.speakerAt ?? ids.length, ids.length)
      ids.splice(at, 0, SPEAKER_ID)
    }
    return ids
  }, [sortBabies, layout.speakerAt])

  const isCollapsed = useCallback((uid: string) => layout.collapsed.includes(uid), [layout.collapsed])

  const toggleCollapsed = useCallback((uid: string) => {
    const collapsed = layout.collapsed.includes(uid)
      ? layout.collapsed.filter((u) => u !== uid)
      : [...layout.collapsed, uid]
    update({ ...layout, collapsed })
  }, [layout, update])

  // Moves one item a place within the list as shown (cameras and the Sound +
  // Light alike), and saves the cameras' order and where the speaker sits
  const moveItem = useCallback((shown: string[], id: string, direction: -1 | 1) => {
    const from = shown.indexOf(id)
    const to = from + direction
    if (from === -1 || to < 0 || to >= shown.length) return

    const next = [...shown]
    ;[next[from], next[to]] = [next[to], next[from]]
    const speakerAt = next.includes(SPEAKER_ID) ? next.indexOf(SPEAKER_ID) : layout.speakerAt
    update({ ...layout, order: next.filter((x) => x !== SPEAKER_ID), speakerAt })
  }, [layout, update])

  return { sortBabies, arrange, isCollapsed, toggleCollapsed, moveItem }
}
