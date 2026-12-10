import { describe, it, expect, beforeEach } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import { get } from 'svelte/store'
import UpdateBadge from '../../src/components/shell/UpdateBadge.svelte'
import { updateDialogOpen } from '../../src/lib/stores/updates.js'

describe('UpdateBadge', () => {
  beforeEach(() => updateDialogOpen.set(false))

  it('opens the update dialog when a newer version exists', async () => {
    render(UpdateBadge, { version: '2.11.0' })
    const badge = screen.getByRole('button', { name: /v2\.11\.0 available/ })
    expect(badge.getAttribute('aria-haspopup')).toBe('dialog')
    await fireEvent.click(badge)
    expect(get(updateDialogOpen)).toBe(true)
  })

  it('renders nothing without a newer version', () => {
    render(UpdateBadge, { version: '' })
    expect(screen.queryByRole('button')).toBeNull()
  })
})
