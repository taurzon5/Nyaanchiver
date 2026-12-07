import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { WebSocketClient, type WebSocketConnectionState } from '../../src/lib/websocket/client.js'

// A socket the test opens or drops by hand.
class FakeSocket {
  static OPEN = 1
  static made: FakeSocket[] = []
  readyState = 0
  onopen: (() => void) | null = null
  onclose: (() => void) | null = null
  onmessage: ((e: { data: string }) => void) | null = null
  onerror: ((e: unknown) => void) | null = null
  constructor(readonly url: string) {
    FakeSocket.made.push(this)
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  close() {
    this.readyState = 3
    this.onclose?.()
  }
}

function lastSocket(): FakeSocket {
  return FakeSocket.made[FakeSocket.made.length - 1]
}

// The client used to stop after ten tries (~30s): a daemon back after a longer outage, or a laptop
// waking up, left the app without live updates until a reload (decisions/258).
describe('WebSocketClient reconnects', () => {
  let states: WebSocketConnectionState[]
  let delays: number[]

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('WebSocket', FakeSocket)
    vi.spyOn(console, 'log').mockImplementation(() => {})
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const realSetTimeout = globalThis.setTimeout
    delays = []
    vi.spyOn(globalThis, 'setTimeout').mockImplementation(((fn: () => void, ms?: number) => {
      delays.push(ms ?? 0)
      return realSetTimeout(fn, ms)
    }) as typeof setTimeout)
    FakeSocket.made = []
    states = []
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('keeps trying past ten failed tries, waiting longer each time up to 30 seconds', async () => {
    new WebSocketClient().connect(() => {}, (s) => states.push(s))
    for (let i = 0; i < 14; i++) {
      lastSocket().close()
      await vi.advanceTimersByTimeAsync(30000)
    }
    expect(FakeSocket.made).toHaveLength(15)
    expect(delays.slice(0, 6)).toEqual([3000, 6000, 12000, 24000, 30000, 30000])
    expect(Math.max(...delays)).toBe(30000)
  })

  it('reads disconnected after three failed tries while it keeps trying, and connected once one works', async () => {
    new WebSocketClient().connect(() => {}, (s) => states.push(s))
    for (let i = 0; i < 4; i++) {
      lastSocket().close()
      await vi.advanceTimersByTimeAsync(30000)
    }
    expect(states).toEqual(['reconnecting', 'reconnecting', 'reconnecting', 'disconnected'])
    lastSocket().open()
    expect(states.at(-1)).toBe('connected')

    // A drop after it connected starts over at the shortest wait.
    lastSocket().close()
    expect(delays.at(-1)).toBe(3000)
    expect(states.at(-1)).toBe('reconnecting')
  })

  it('opens nothing after disconnect, even with a try already scheduled', async () => {
    const client = new WebSocketClient()
    client.connect(() => {}, (s) => states.push(s))
    lastSocket().close()
    client.disconnect()
    await vi.advanceTimersByTimeAsync(120000)
    expect(FakeSocket.made).toHaveLength(1)
  })
})
