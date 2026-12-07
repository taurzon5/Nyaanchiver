import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte'
import Notifications from '../../src/routes/Notifications.svelte'
import * as client from '../../src/lib/api/client.js'

vi.mock('../../src/lib/api/client.js', () => ({
  getConfig: vi.fn(),
  updateNotifications: vi.fn(),
  testWebhook: vi.fn(),
  previewWebhook: vi.fn(),
}))

describe('Notifications — load failure', () => {
  // The form's starting values are empty placeholders: shown after a failed load, its Save did
  // nothing at all, and saving them would have replaced every webhook with none.
  it('shows a retry instead of the form when the config fails to load', async () => {
    vi.mocked(client.getConfig).mockRejectedValueOnce(new Error('daemon unreachable'))
    render(Notifications)

    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load configuration')
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
    expect(screen.queryByLabelText('Batch window (seconds)')).toBeNull()

    vi.mocked(client.getConfig).mockResolvedValueOnce({ notifications: { webhooks: [], batch_window_seconds: 0 } } as never)
    await fireEvent.click(screen.getByRole('button', { name: 'Try Again' }))
    await waitFor(() => expect(screen.getByLabelText('Batch window (seconds)')).toBeInTheDocument())
    expect(client.getConfig).toHaveBeenCalledTimes(2)
    expect(client.updateNotifications).not.toHaveBeenCalled()
  })
})
