/**
 * Nyaa's anime categories the search reads, in the fallback order (decisions/180): a later one is
 * searched only when the earlier ones found nothing. Nyaa's Anime Music Video category is not one:
 * OP/EDs get a section of their own.
 */
export const NYAA_CATEGORIES = ['english', 'non-english', 'raw'] as const

export type NyaaCategory = (typeof NYAA_CATEGORIES)[number]

/** config.json's nyaa_sections, and a download queue's own. */
export interface NyaaSections {
  categories: NyaaCategory[]
  trusted_only: boolean
}

/** What the app searched before the setting: English-translated, every uploader. */
export const DEFAULT_NYAA_SECTIONS: NyaaSections = { categories: ['english'], trusted_only: false }

/** The sections as the server reads them: known categories in the fallback order, none = English. */
export function normalizeSections(s: Partial<NyaaSections> | null | undefined): NyaaSections {
  const categories = NYAA_CATEGORIES.filter((c) => s?.categories?.includes(c))
  return { categories: categories.length > 0 ? categories : ['english'], trusted_only: !!s?.trusted_only }
}

/** A one-line summary ("English-translated, then Raw · trusted only"), with the labels given. */
export function summarizeSections(s: NyaaSections, label: (c: NyaaCategory) => string, trusted: string): string {
  const list = normalizeSections(s).categories.map(label).join(' → ')
  return s.trusted_only ? `${list} · ${trusted}` : list
}
