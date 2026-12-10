import { writable } from 'svelte/store'
import type { UpdateChannel } from '../api/client.js'

/**
 * The update dialog: one instance, in AppShell, opened by the update badge in NavRail or MoreMenu.
 * Not rendered inside the rail: the rail is a stacking context (sticky, z-30), and a modal in it
 * would sit under whatever the page stacks higher.
 */
export const updateDialogOpen = writable(false)

/**
 * The update settings the dialog just saved (PUT /config/updates). Configuration holds a copy of the
 * whole config with its own baseline (decisions/129): without this it would show the old values
 * and its next Save would put them back.
 */
export const savedUpdateSettings = writable<{ update_channel: UpdateChannel; auto_update: boolean } | null>(null)
