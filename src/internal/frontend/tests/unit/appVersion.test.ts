import { describe, it, expect, beforeEach } from 'vitest'
import { get } from 'svelte/store'
import { appVersion, noteAppVersion } from '../../src/lib/stores/appVersion.js'

// The rail's version line and update badge follow every later read of /status or /update, so an
// update made outside the tab (auto-update, the CLI) or a channel changed in the update dialog shows
// without a reload.
describe('noteAppVersion', () => {
  beforeEach(() => appVersion.set({ version: '0.2.2-rc.3', latest: '0.2.2-rc.4' }))

  it('takes a newer running version and drops a badge it no longer needs', () => {
    noteAppVersion('0.2.2-rc.4', '')
    expect(get(appVersion)).toEqual({ version: '0.2.2-rc.4', latest: '' })
  })

  it('takes the newest release a channel change found', () => {
    noteAppVersion('0.2.2-rc.3', '0.2.3')
    expect(get(appVersion)).toEqual({ version: '0.2.2-rc.3', latest: '0.2.3' })
  })

  it('ignores a read without a version', () => {
    noteAppVersion(undefined, undefined)
    noteAppVersion('', '9.9.9')
    expect(get(appVersion)).toEqual({ version: '0.2.2-rc.3', latest: '0.2.2-rc.4' })
  })
})
