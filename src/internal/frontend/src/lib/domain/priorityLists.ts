import type { FamilyRanking, Priorities } from "../api/client.js"

/**
 * The lists of a ranking (decisions/195), addressed by one key: the shared ones by name
 * ("resolutions", "families", "ignore_list") and a family's own as "<family>.<list>"
 * ("bd.fansubs"). The Priorities page edits, compares and saves them through these keys, so a change
 * to one family's list never touches another family's.
 */
export const FAMILIES = ["bd", "web", "dvd_tv"] as const
export type Family = (typeof FAMILIES)[number]

export const SHARED_LISTS = ["resolutions", "families", "ignore_list"] as const
export type SharedListKey = (typeof SHARED_LISTS)[number]

export const FAMILY_LISTS = ["criteria_order", "languages", "sources", "fansubs", "codecs", "audio"] as const
export type FamilyListKey = (typeof FAMILY_LISTS)[number]

export type ListKey = SharedListKey | `${Family}.${FamilyListKey}`

/**
 * The criteria a family's own ranking can order, every one shown checked or not. Uncensored and
 * resolution are not among them: they compare every release before the family does.
 */
export const FAMILY_CRITERIA = ["language", "health", "source", "codec", "fansub", "audio", "size"]

/** Every list key: the shared lists, then each family's. */
export const LIST_KEYS: ListKey[] = [
  ...SHARED_LISTS,
  ...FAMILIES.flatMap((f) => FAMILY_LISTS.map((l) => `${f}.${l}` as ListKey)),
]

export function familyKey(family: Family, list: FamilyListKey): ListKey {
  return `${family}.${list}`
}

/** The list's own name, without the family: "bd.codecs" → "codecs". */
export function leaf(key: ListKey): SharedListKey | FamilyListKey {
  const dot = key.indexOf(".")
  return (dot < 0 ? key : key.slice(dot + 1)) as SharedListKey | FamilyListKey
}

/** The family a key belongs to, null for a shared list. */
export function familyOf(key: ListKey): Family | null {
  const dot = key.indexOf(".")
  return dot < 0 ? null : (key.slice(0, dot) as Family)
}

/** The list at key; empty when the ranking has none there (an old or partial answer). */
export function getList(p: Priorities | null | undefined, key: ListKey): string[] {
  if (!p) return []
  const family = familyOf(key)
  if (!family) return p[key as SharedListKey] ?? []
  return p[family]?.[leaf(key) as FamilyListKey] ?? []
}

/** A copy of p with the list at key replaced; every other list is left as it is. */
export function withList(p: Priorities, key: ListKey, list: string[]): Priorities {
  const family = familyOf(key)
  if (!family) return { ...p, [key]: [...list] }
  const ranking: FamilyRanking = { ...p[family], [leaf(key)]: [...list] }
  return { ...p, [family]: ranking }
}
