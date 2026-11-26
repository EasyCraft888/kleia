/**
 * Whether content sent to `url` leaves this computer, as the backend's
 * ports.LeavesMachine decides it (ADR 0057): a loopback host (localhost,
 * 127.0.0.0/8, ::1) or a server marked trusted does not; an address that
 * does not parse does.
 */
export function leavesMachine(url: string, trusted: boolean): boolean {
  if (trusted) {
    return false
  }
  let host: string
  try {
    host = new URL(url).hostname
  } catch {
    return true
  }
  if (host === 'localhost' || host === '[::1]') {
    return false
  }
  return !/^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(host)
}

/** The host of `url`, or `url` itself when it does not parse. */
export function hostOf(url: string): string {
  try {
    return new URL(url).hostname
  } catch {
    return url
  }
}
