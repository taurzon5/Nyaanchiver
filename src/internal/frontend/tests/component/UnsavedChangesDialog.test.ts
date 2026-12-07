import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte'
import { get } from 'svelte/store'
import UnsavedChangesDialog from '../../src/components/UnsavedChangesDialog.svelte'
import { pendingLeave, setUnsaved, stayOnPage } from '../../src/lib/stores/unsavedChanges.js'

// Leaving a page with unsaved changes asks in the app's own dialog: Save, or Exit anyway
// (decisions/129).
describe('unsaved changes dialog', () => {
  beforeEach(() => history.replaceState(null, '', '#/config'))
  afterEach(() => {
    setUnsaved('config', false)
    setUnsaved('other', false)
    stayOnPage()
  })

  it('shows only while a route change waits', async () => {
    render(UnsavedChangesDialog)
    expect(screen.queryByTestId('unsaved-changes-dialog')).toBeNull()
    pendingLeave.set('http://localhost/#/logs')
    expect(await screen.findByTestId('unsaved-changes-dialog')).toBeTruthy()
    expect(screen.getByText(/unsaved changes/i)).toBeTruthy()
  })

  it('Exit anyway goes where the user was going', async () => {
    setUnsaved('config', true, vi.fn())
    render(UnsavedChangesDialog)
    pendingLeave.set(new URL('#/logs', window.location.href).href)
    await fireEvent.click(await screen.findByRole('button', { name: /exit anyway/i }))
    expect(window.location.hash).toBe('#/logs')
    expect(get(pendingLeave)).toBeNull()
  })

  it('Save runs the page\'s Save first', async () => {
    const save = vi.fn(async () => setUnsaved('config', false))
    setUnsaved('config', true, save)
    render(UnsavedChangesDialog)
    pendingLeave.set(new URL('#/logs', window.location.href).href)
    await fireEvent.click(await screen.findByRole('button', { name: /^save$/i }))
    await waitFor(() => expect(window.location.hash).toBe('#/logs'))
    expect(save).toHaveBeenCalledOnce()
  })

  it('offers no Save when a dirty page has none, and Escape stays', async () => {
    setUnsaved('other', true)
    render(UnsavedChangesDialog)
    pendingLeave.set(new URL('#/logs', window.location.href).href)
    await screen.findByTestId('unsaved-changes-dialog')
    expect(screen.queryByRole('button', { name: /^save$/i })).toBeNull()
    await fireEvent.keyDown(window, { key: 'Escape' })
    await waitFor(() => expect(get(pendingLeave)).toBeNull())
    expect(window.location.hash).toBe('#/config')
  })
})
