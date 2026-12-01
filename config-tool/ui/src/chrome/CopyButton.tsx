/** A button that copies a text to the clipboard, falling back to selecting it for a manual copy. */
import { useEffect, useRef, useState, type RefObject } from 'react'
import { COPIED_TEXT, COPY_LABEL, manualCopyText } from './copyText'

/** How long "Copied" stays before the status clears. */
export const COPIED_STATUS_MS = 2000

/** Copies `text`; without a usable clipboard API it selects `select`'s content and asks for the shortcut instead. */
export function CopyButton({ text, select, label = COPY_LABEL }: { text: string; select: RefObject<HTMLElement | null>; label?: string }) {
  const [status, setStatus] = useState('')
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const manual = () => {
    clearTimeout(timer.current)
    const selection = window.getSelection()
    if (select.current && selection) {
      const range = document.createRange()
      range.selectNodeContents(select.current)
      selection.removeAllRanges()
      selection.addRange(range)
    }
    setStatus(manualCopyText())
  }
  const copied = () => {
    clearTimeout(timer.current)
    setStatus(COPIED_TEXT)
    timer.current = setTimeout(() => setStatus(''), COPIED_STATUS_MS)
  }
  const copy = () => {
    // Insecure contexts and some embedded webviews have no clipboard API at all.
    if (!navigator.clipboard?.writeText) return manual()
    navigator.clipboard.writeText(text).then(copied, manual)
  }

  return (
    <>
      <button type="button" onClick={copy}>
        {label}
      </button>{' '}
      <span className="hint" role="status" aria-live="polite">
        {status}
      </span>
    </>
  )
}
