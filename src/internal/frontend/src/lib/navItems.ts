/**
 * Single source of the shell's navigation items (UI redesign Phase 1, spec §5).
 *
 * Before that phase, `components/Layout.svelte` wrote the six navigation links TWICE — one block
 * for the desktop header, another for the mobile menu — with the active-state classes repeated in
 * each block. `NavRail`, `NavTabBar` and `MoreMenu` consume the arrays below instead of declaring
 * the list again.
 *
 * `label` holds the REFERENCE to the paraglide message function (not the resolved text). Those
 * functions read the current locale via `getLocale()` (they aren't stores), so they have to be
 * called inside the reactive `$: T = $locale && { ... }` block already used across the app — only
 * then does a language switch trigger a new render. Whoever consumes this array should map
 * `item.label()` inside that reactive block, not straight in the template.
 */
import { Activity, Archive, Ban, Bell, BookOpen, BookPlus, Bug, Download, Ellipsis, FileSearch, Filter, Globe, KeyRound, Link, List, ListChecks, ListOrdered, Plus, ScrollText, Settings } from '@lucide/svelte'
import * as m from './i18n/messages.js'
import type { Section } from './stores/section.js'

/** Every Lucide icon used here has this same component signature. */
type IconComponent = typeof Activity

export interface NavItem {
  /** stable id — the #each key and the suffix of other derived ids (e.g. inputs, testids) */
  id: string
  /** target (hash) route, e.g. '/status' */
  path: string
  /** extra paths that also mark this item as active (e.g. '/' for Status) */
  activePaths?: string[]
  icon: IconComponent
  /** i18n message function — call it inside a reactive `$: T = $locale && {...}` */
  label: () => string
  /**
   * Shorter label for the bottom tab bar, where a column is ~70px at 390px. Only for items whose
   * full label doesn't fit there in some locale ("Configuration", "Adicionar anime"); the rail and
   * the MoreMenu keep `label`.
   */
  shortLabel?: () => string
}

/**
 * Top group of the rail / first columns of the tab bar: Status, Downloads, Add anime.
 *
 * One order serves both shells on purpose. On the rail it's by visit frequency (Status is home,
 * Downloads is where you keep coming back to, adding is occasional — rare with an AniList account).
 * On the tab bar it lands "Add anime" in the 3rd of 5 columns: the center slot, under the thumb,
 * where a creation action is expected. Don't move it back into the MoreMenu (where it was born):
 * that hid the only action an install without an AniList account has to take.
 */
export const primaryNavItems: NavItem[] = [
  { id: 'status', path: '/status', activePaths: ['/'], icon: Activity, label: m.nav_status },
  { id: 'downloads', path: '/downloads', icon: Download, label: m.nav_downloads },
  { id: 'add', path: '/add', icon: Plus, label: m.nav_add_anime, shortLabel: m.nav_add_anime_short },
]

/**
 * The rail's middle group, between the primary items and Configuration, each group behind a
 * divider: the releases held for review (decisions/172), the files found on disk (decisions/215),
 * the in-app browser and what it gathered
 * (the in-app browser spec), and the app's blacklist (decisions/155). The mobile tab bar has no room for a sixth column,
 * so there it sits at the top of the MoreMenu instead (MoreMenu's `showFooterControls` marks that
 * context).
 */
export const libraryNavItems: NavItem[] = [
  { id: 'review', path: '/review', icon: ListChecks, label: m.nav_review },
  { id: 'found', path: '/found', icon: FileSearch, label: m.nav_found },
  { id: 'browser', path: '/browser', icon: Globe, label: m.nav_browser },
  { id: 'gathered', path: '/gathered', icon: Link, label: m.nav_gathered },
  { id: 'blacklist', path: '/blacklist', icon: Ban, label: m.nav_blacklist },
]

/**
 * The Books section's top group (the books spec, section 1): its title list, Downloads (shared) and
 * Add book, in the same three places the anime ones take, so the tab bar keeps its five columns.
 */
export const bookPrimaryNavItems: NavItem[] = [
  { id: 'books', path: '/books', icon: BookOpen, label: m.nav_books },
  { id: 'downloads', path: '/downloads', icon: Download, label: m.nav_downloads },
  { id: 'add-book', path: '/books/add', icon: BookPlus, label: m.nav_add_book, shortLabel: m.nav_add_book_short },
]

/** The section's top and middle groups: the Books section has no middle group (review, found files,
 * the in-app browser and the blacklist are anime's). */
export function sectionNavItems(s: Section): { primary: NavItem[]; library: NavItem[] } {
  return s === 'books' ? { primary: bookPrimaryNavItems, library: [] } : { primary: primaryNavItems, library: libraryNavItems }
}

/** Bottom group of the rail (after the divider) / third column of the tab bar: Configuration. */
export const secondaryNavItems: NavItem[] = [
  { id: 'config', path: '/config', icon: Settings, label: m.nav_config, shortLabel: m.nav_config_short },
]

/** Items hosted inside the MoreMenu, behind the "More" trigger. */
export const moreMenuItems: NavItem[] = [
  { id: 'notifications', path: '/notifications', icon: Bell, label: m.nav_notifications },
  { id: 'priorities', path: '/priorities', icon: ListOrdered, label: m.nav_priorities },
  { id: 'lists', path: '/lists', icon: List, label: m.nav_lists },
  { id: 'filters', path: '/filters', icon: Filter, label: m.nav_filters },
  { id: 'logs', path: '/logs', icon: ScrollText, label: m.nav_logs },
  { id: 'report', path: '/report', icon: Bug, label: m.nav_report },
  { id: 'backups', path: '/backups', icon: Archive, label: m.nav_backups },
  { id: 'account', path: '/account', icon: KeyRound, label: m.nav_account },
]

/** Icon + label of the "More" trigger itself — not a route, it opens the MoreMenu. */
export const moreTriggerIcon: IconComponent = Ellipsis
export const moreTriggerLabel: () => string = m.nav_more

/**
 * Does currentPath match this item's route (exactly or one of the activePaths)? Takes only the
 * subset of fields used (not the whole `NavItem`) because callers usually already mapped `label`
 * from a function to a resolved string (see the `$: T = $locale && {...}` of
 * NavRail/NavTabBar/MoreMenu) before checking the active item.
 */
export function isNavItemActive(
  item: Pick<NavItem, 'path' | 'activePaths'>,
  currentPath: string,
): boolean {
  return currentPath === item.path || (item.activePaths ?? []).includes(currentPath)
}

/**
 * Is currentPath one of the routes hosted in the MoreMenu? Used to highlight the "More" trigger.
 * `withLibrary` on the mobile tab bar, whose MoreMenu also hosts `libraryNavItems`.
 */
export function isMoreMenuActive(currentPath: string, withLibrary = false): boolean {
  const items = withLibrary ? [...libraryNavItems, ...moreMenuItems] : moreMenuItems
  return items.some((item) => isNavItemActive(item, currentPath))
}
