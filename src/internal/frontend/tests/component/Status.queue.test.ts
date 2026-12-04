import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import Status from '../../src/routes/Status.svelte'
import * as client from '../../src/lib/api/client.js'
import type { AnimeInfo, Queue, StatusResponse } from '../../src/lib/api/client.js'
import { setHash } from '../route'

vi.mock('../../src/lib/api/client.js', () => ({
  getStatus: vi.fn(),
  getAnimes: vi.fn(),
  getConfig: vi.fn(),
  triggerCheck: vi.fn(),
  startDaemon: vi.fn(),
  stopDaemon: vi.fn(),
  getTorrents: vi.fn(),
  getLastCheck: vi.fn(),
  getQueues: vi.fn(),
}))

vi.mock('../../src/lib/websocket/client.js', () => ({
  WebSocketClient: class {
    connect() {}
    disconnect() {}
  },
}))

function anime(id: number, name: string): AnimeInfo {
  return {
    anime_id: id,
    name,
    episodes_downloaded: 0,
    episodes_released: 12,
    episodes_watched: 0,
    episodes_pending: 12,
    total_episodes: 12,
    latest_episode_number: 1,
    last_download_date: '2026-01-01T00:00:00Z',
    media_status: 'RELEASING',
  }
}

function queue(id: string, name: string, animes: number[], isDefault = false): Queue {
  return { id, name, default: isDefault, animes, priorities: {} as never, nyaa_sections: null } as Queue
}

async function renderWith(queues: Queue[]) {
  vi.mocked(client.getStatus).mockResolvedValue({
    status: 'running',
    last_check: '2026-08-19T12:00:00Z',
    has_error: false,
    version: '1.0.0',
    disk_total: 100,
    disk_free: 90,
    disk_low: false,
  } as StatusResponse)
  vi.mocked(client.getAnimes).mockResolvedValue([anime(1, 'In Default'), anime(2, 'In Fast')])
  vi.mocked(client.getConfig).mockResolvedValue({ check_interval: 60 } as never)
  vi.mocked(client.getTorrents).mockResolvedValue([])
  vi.mocked(client.getLastCheck).mockResolvedValue({ finished_at: '0001-01-01T00:00:00Z', pass_error: '', problems: [], limits: [] })
  vi.mocked(client.getQueues).mockResolvedValue(queues)
  render(Status)
  for (let i = 0; i < 4; i++) await tick()
}

// The anime list says which download queue each anime searches in (decisions/164), once there is
// more than the default queue; an anime in no queue of its own is in the default one.
describe('Status — queue chip', () => {
  beforeEach(() => {
    setHash('#/status')
  })

  it('names each anime its queue when there are several', async () => {
    await renderWith([queue('default', 'Default', [], true), queue('fast', 'Fast', [2])])
    expect(screen.getAllByText('Queue Default').length).toBeGreaterThan(0)
    expect(screen.getAllByText('Queue Fast').length).toBeGreaterThan(0)
  })

  it('shows no queue chip with only the default queue', async () => {
    await renderWith([queue('default', 'Default', [], true)])
    expect(screen.queryByText('Queue Default')).toBeNull()
  })
})
