import { get } from 'svelte/store'
import { WebSocketClient, type WebSocketStatusCallback } from './client.js'
import { wsConnectionState } from '../stores/wsState.js'

// One WebSocket for the whole app. The connection dot lives in the shell (NavRail/MoreMenu), on
// every screen, so the connection has to outlive any one screen: AppShell opens it on mount.
// Screens used to open their own and close it in onDestroy — leaving Status turned the dot red,
// and landing straight on #/config showed red with the daemon fine.

let client: WebSocketClient | null = null
const statusListeners = new Set<WebSocketStatusCallback>()
const messageListeners = new Map<string, Set<(data: unknown) => void>>()

function open(): void {
  client?.disconnect()
  const c = new WebSocketClient()
  client = c
  wsConnectionState.set('connecting')
  c.connect(
    (status, lastCheck, hasError) => {
      for (const listener of statusListeners) listener(status, lastCheck, hasError)
    },
    // A replaced client still fires 'disconnected' from its own onclose, possibly after the new
    // one connected — only the current client may write the state.
    (state) => {
      if (client === c) wsConnectionState.set(state)
    },
    (type, data) => {
      for (const listener of messageListeners.get(type) ?? []) listener(data)
    },
  )
}

/**
 * Opens the connection unless one is already up or retrying. The client never stops retrying, but
 * after a few failed tries it reports 'disconnected' and waits up to 30s between tries
 * (decisions/258); calling this from a screen's onMount starts over at once, with a fresh client.
 */
export function ensureWsConnected(): void {
  if (client && get(wsConnectionState) !== 'disconnected') return
  open()
}

/** Drops the current connection and starts over (the Downloads banner's "Reconnect"). */
export function reconnectWs(): void {
  open()
}

/** Subscribes to daemon status pushes. Returns the unsubscribe function, for onDestroy. */
export function onDaemonStatus(listener: WebSocketStatusCallback): () => void {
  statusListeners.add(listener)
  return () => {
    statusListeners.delete(listener)
  }
}

/**
 * Subscribes to one type of push other than the daemon status (the in-app browser's
 * "browser_status" and "browser_gathered"). Returns the unsubscribe function, for onDestroy.
 */
export function onWsMessage<T = unknown>(type: string, listener: (data: T) => void): () => void {
  let set = messageListeners.get(type)
  if (!set) {
    set = new Set()
    messageListeners.set(type, set)
  }
  const l = listener as (data: unknown) => void
  set.add(l)
  return () => {
    set.delete(l)
  }
}

/** Tests only: forget the connection and the listeners between cases. */
export function resetSharedWs(): void {
  client?.disconnect()
  client = null
  statusListeners.clear()
  messageListeners.clear()
  wsConnectionState.set('connecting')
}
