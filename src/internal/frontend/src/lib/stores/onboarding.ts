import { writable } from 'svelte/store'
import { readStored, removeStored, writeStored } from '../utils/browserStorage.js'

/**
 * The first-steps card: dismissal and the steps the user marked as done. Same shape as
 * `theme.ts`: `localStorage` through `browserStorage.ts`, which never throws (decisions/260).
 *
 * Per BROWSER on purpose, not fields in `config.json` (decisions/063). A config field
 * would follow the user, but would put a UI preference into a schema the daemon reads and
 * would apply to every device at once.
 */
const DISMISSED_KEY = 'onboarding-dismissed'
const DONE_KEY = 'onboarding-done'

/** The order is the numbering on the card. */
export const ONBOARDING_STEP_IDS = ['library', 'source', 'check'] as const
export type OnboardingStepId = (typeof ONBOARDING_STEP_IDS)[number]

function createOnboardingDismissed() {
  const { subscribe, set } = writable<boolean>(readStored(DISMISSED_KEY) === 'true')

  return {
    subscribe,
    set: (value: boolean) => {
      writeStored(DISMISSED_KEY, String(value))
      set(value)
    },
  }
}

function readDone(): OnboardingStepId[] {
  try {
    const parsed = JSON.parse(readStored(DONE_KEY) ?? '[]')
    // Storage is hand-editable and survives versions: filtering by known ids keeps junk in
    // there from counting as a completed step (and making the card vanish on its own).
    return Array.isArray(parsed) ? parsed.filter((id) => ONBOARDING_STEP_IDS.includes(id)) : []
  } catch {
    return []
  }
}

/**
 * Marked by HAND, not derived from daemon state: steps 1 and 3 already started green on a
 * fresh install (the folder has a default and the pass runs on its own), which made the
 * tutorial look half-done before the user had read anything.
 */
function createOnboardingDone() {
  const { subscribe, update } = writable<OnboardingStepId[]>(readDone())

  return {
    subscribe,
    toggle: (id: OnboardingStepId) =>
      update((done) => {
        const next = done.includes(id) ? done.filter((d) => d !== id) : [...done, id]
        writeStored(DONE_KEY, JSON.stringify(next))
        return next
      }),
    reset: () => {
      removeStored(DONE_KEY)
      update(() => [])
    },
  }
}

export const onboardingDismissed = createOnboardingDismissed()
export const onboardingDone = createOnboardingDone()
