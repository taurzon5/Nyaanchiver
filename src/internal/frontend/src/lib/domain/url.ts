/**
 * Puts a scheme on an address typed without one, as the daemon does (files.WithScheme): http:// for
 * a service on this machine or the local network (localhost, an IP address, a name with no dot or a
 * .local/.lan/.home/.internal/.home.arpa one, or one given with a port), https:// for a public name.
 * A value with a scheme, or empty, comes back trimmed and otherwise as it was. The daemon has the
 * same rule in files/urls.go: change both (decisions/223).
 */
export function withScheme(raw: string | undefined | null): string {
  const s = (raw ?? '').trim()
  if (s === '' || s.includes('://')) return s
  return (isLocalHost(s) ? 'http://' : 'https://') + s
}

function isLocalHost(s: string): boolean {
  const hostport = s.split('/')[0]
  let host = hostport
  let port = ''
  const bracketed = /^\[([^\]]+)\](?::(\d+))?$/.exec(hostport)
  if (bracketed) {
    host = bracketed[1]
    port = bracketed[2] ?? ''
  } else if ((hostport.match(/:/g) ?? []).length === 1) {
    ;[host, port] = hostport.split(':')
  }
  host = host.toLowerCase()
  if (port !== '' || host === 'localhost' || /^\d{1,3}(\.\d{1,3}){3}$/.test(host) || host.includes(':') || !host.includes('.')) {
    return true
  }
  return ['.local', '.lan', '.home', '.internal', '.home.arpa', '.localhost'].some((suffix) => host.endsWith(suffix))
}
