import { describe, it, expect, vi } from 'vitest'
import { render, fireEvent } from '@testing-library/svelte'
import { tick } from 'svelte'
import Modal from '../../src/components/ui/Modal.svelte'

// Every Modal listens for keys on the window: with a dialog opened over another, one Escape
// closed both.
describe('Modal — stacked dialogs', () => {
  it('Escape closes only the dialog opened last', async () => {
    const closeBelow = vi.fn()
    const closeAbove = vi.fn()
    const below = render(Modal, { props: { open: true }, events: { close: closeBelow } })
    await tick()
    const above = render(Modal, { props: { open: true }, events: { close: closeAbove } })
    await tick()

    await fireEvent.keyDown(window, { key: 'Escape' })
    expect(closeAbove).toHaveBeenCalledTimes(1)
    expect(closeBelow).not.toHaveBeenCalled()

    // Once the top one closes, Escape reaches the one below.
    await above.rerender({ open: false })
    await fireEvent.keyDown(window, { key: 'Escape' })
    expect(closeBelow).toHaveBeenCalledTimes(1)
    expect(closeAbove).toHaveBeenCalledTimes(1)

    below.unmount()
    above.unmount()
  })
})
