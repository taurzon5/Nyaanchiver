import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/svelte'
import NyaaSectionsEditor from '../../src/components/NyaaSectionsEditor.svelte'
import type { NyaaSections } from '../../src/lib/domain/nyaaSections'

function renderEditor(sections: NyaaSections) {
  const changes: NyaaSections[] = []
  render(NyaaSectionsEditor, {
    props: { sections, idPrefix: 't' },
    events: { change: (e: CustomEvent<NyaaSections>) => changes.push(e.detail) },
  })
  return changes
}

describe('NyaaSectionsEditor (decisions/180)', () => {
  it('ticks a category into the fallback order and says what each one costs', async () => {
    const changes = renderEditor({ categories: ['english'], trusted_only: false })
    expect(screen.getByText(/you need subtitles from somewhere else/)).toBeTruthy()
    expect(screen.getByText(/can't choose by it yet/)).toBeTruthy()
    expect(screen.getByText(/Drops good groups Nyaa never marked/)).toBeTruthy()

    await fireEvent.click(screen.getByRole('checkbox', { name: 'Raw' }))
    expect(changes.at(-1)).toEqual({ categories: ['english', 'raw'], trusted_only: false })
  })

  it('keeps the last category on', () => {
    renderEditor({ categories: ['raw'], trusted_only: false })
    expect((screen.getByRole('checkbox', { name: 'Raw' }) as HTMLInputElement).disabled).toBe(true)
    expect((screen.getByRole('checkbox', { name: 'English-translated' }) as HTMLInputElement).disabled).toBe(false)
  })

  it('turns trusted-only on', async () => {
    const changes = renderEditor({ categories: ['english'], trusted_only: false })
    await fireEvent.click(screen.getByRole('switch', { name: 'Trusted uploaders only' }))
    expect(changes.at(-1)).toEqual({ categories: ['english'], trusted_only: true })
  })
})
