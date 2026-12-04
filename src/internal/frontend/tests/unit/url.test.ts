import { describe, expect, it } from 'vitest'
import { withScheme } from '../../src/lib/domain/url'

// The same cases as files.TestWithScheme: the daemon and the page add the same scheme.
describe('withScheme', () => {
  const cases: Record<string, string> = {
    '': '',
    'http://192.168.1.5:8080': 'http://192.168.1.5:8080',
    'https://ntfy.sh/topic': 'https://ntfy.sh/topic',
    '192.168.1.5:8080': 'http://192.168.1.5:8080',
    ' 10.0.0.2 ': 'http://10.0.0.2',
    'localhost:8111': 'http://localhost:8111',
    '[fd00::5]:8080': 'http://[fd00::5]:8080',
    'qbittorrent:8080': 'http://qbittorrent:8080',
    shoko: 'http://shoko',
    'nas.local/qbt': 'http://nas.local/qbt',
    'qbt.example.com:8443': 'http://qbt.example.com:8443',
    'ntfy.sh/my-topic': 'https://ntfy.sh/my-topic',
    'discord.com/api/webhooks/': 'https://discord.com/api/webhooks/',
  }
  for (const [input, want] of Object.entries(cases)) {
    it(`${JSON.stringify(input)} → ${JSON.stringify(want)}`, () => {
      expect(withScheme(input)).toBe(want)
    })
  }
})
