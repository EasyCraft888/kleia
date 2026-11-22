/**
 * Runs `proceed` once nothing unsaved stands in the way: at once when the
 * editor is clean, after the user agreed to discard the changes otherwise.
 */
export type LeaveGuard = (proceed: () => void) => void
