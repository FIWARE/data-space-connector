/** The copy button's copy. */
export const COPY_LABEL = 'Copy'
export const COPIED_TEXT = 'Copied'

/** The manual copy hint, with the platform's shortcut. */
export function manualCopyText(userAgent: string = navigator.userAgent): string {
  return `Press ${/Mac|iPhone|iPad/.test(userAgent) ? '⌘C' : 'Ctrl+C'} to copy`
}
