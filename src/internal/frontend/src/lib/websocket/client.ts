export interface WebSocketMessage {
  type: string
  data: {
    status: string
    last_check: string
    has_error: boolean
  }
}

export type WebSocketStatusCallback = (status: string, lastCheck: string, hasError: boolean) => void
export type WebSocketConnectionState = 'connected' | 'reconnecting' | 'disconnected'
export type WebSocketConnectionCallback = (state: WebSocketConnectionState) => void
/** Every message other than status_update (the in-app browser's browser_status and browser_gathered). */
export type WebSocketMessageCallback = (type: string, data: unknown) => void

/** The first wait before a reconnect; it doubles on each failed try, up to the cap. */
const FIRST_RECONNECT_DELAY_MS = 3000
const MAX_RECONNECT_DELAY_MS = 30000
/**
 * Failed tries (3 + 6 + 12 s of waiting) after which the state reads 'disconnected': the dot turns
 * red and Downloads shows its banner, while the client keeps trying (decisions/258).
 */
const TRIES_BEFORE_DISCONNECTED = 3

export class WebSocketClient {
  private ws: WebSocket | null = null
  private url: string
  private reconnectAttempts: number = 0
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null
  private shouldReconnect: boolean = true
  private statusCallback: WebSocketStatusCallback | null = null
  private connectionCallback: WebSocketConnectionCallback | null = null
  private messageCallback: WebSocketMessageCallback | null = null

  constructor(baseUrl: string = '') {
    const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const wsHost = baseUrl || window.location.host
    this.url = `${wsProtocol}//${wsHost}/api/v1/ws`
  }

  connect(
    callback: WebSocketStatusCallback,
    connectionCallback?: WebSocketConnectionCallback,
    messageCallback?: WebSocketMessageCallback,
  ): void {
    this.statusCallback = callback
    this.connectionCallback = connectionCallback || null
    this.messageCallback = messageCallback || null
    this.shouldReconnect = true
    this.reconnectAttempts = 0
    this.doConnect()
  }

  private doConnect(): void {
    if (this.ws?.readyState === WebSocket.OPEN) {
      return
    }

    try {
      this.ws = new WebSocket(this.url)

      this.ws.onopen = () => {
        console.log('WebSocket connected')
        this.reconnectAttempts = 0
        this.connectionCallback?.('connected')
      }

      this.ws.onmessage = (event) => {
        try {
          const message: WebSocketMessage = JSON.parse(event.data)
          if (message.type === 'status_update' && message.data && this.statusCallback) {
            this.statusCallback(
              message.data.status,
              message.data.last_check,
              message.data.has_error
            )
          } else if (message.type !== 'status_update') {
            this.messageCallback?.(message.type, message.data)
          }
        } catch (err) {
          console.error('Failed to parse WebSocket message:', err)
        }
      }

      this.ws.onerror = (error) => {
        console.error('WebSocket error:', error)
      }

      this.ws.onclose = () => {
        console.log('WebSocket disconnected')
        this.ws = null
        this.scheduleReconnect()
      }
    } catch (err) {
      console.error('Failed to create WebSocket connection:', err)
      this.scheduleReconnect()
    }
  }

  // Never gives up: a daemon restarted after a long outage, or a laptop waking up, must find the
  // app live again without a reload (decisions/258).
  private scheduleReconnect(): void {
    if (!this.shouldReconnect) {
      this.connectionCallback?.('disconnected')
      return
    }
    this.reconnectAttempts++
    const delay = Math.min(FIRST_RECONNECT_DELAY_MS * 2 ** (this.reconnectAttempts - 1), MAX_RECONNECT_DELAY_MS)
    this.connectionCallback?.(this.reconnectAttempts > TRIES_BEFORE_DISCONNECTED ? 'disconnected' : 'reconnecting')
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      this.doConnect()
    }, delay)
  }

  disconnect(): void {
    this.shouldReconnect = false
    // A replaced client still waiting for its next try would otherwise open a socket nobody owns.
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer)
      this.reconnectTimer = null
    }
    if (this.ws) {
      this.ws.close()
      this.ws = null
    }
  }

  isConnected(): boolean {
    return this.ws?.readyState === WebSocket.OPEN
  }
}
