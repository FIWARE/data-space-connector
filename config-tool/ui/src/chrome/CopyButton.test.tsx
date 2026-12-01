import { act, fireEvent, render, screen } from '@testing-library/react'
import { useRef } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { COPIED_STATUS_MS, CopyButton } from './CopyButton'
import { COPIED_TEXT, manualCopyText } from './copyText'

const TEXT = 'helm repo add a https://a\nhelm install a a/a'

function Harness() {
  const code = useRef<HTMLElement>(null)
  return (
    <>
      <code ref={code}>{TEXT}</code>
      <CopyButton text={TEXT} select={code} />
    </>
  )
}

/** Installs `writeText` as the clipboard API, or removes the API with `undefined`. */
function stubClipboard(writeText?: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { value: writeText && { writeText }, configurable: true })
}

const click = () => act(async () => void fireEvent.click(screen.getByRole('button', { name: 'Copy' })))

describe('CopyButton', () => {
  afterEach(() => {
    vi.useRealTimers()
    window.getSelection()?.removeAllRanges()
  })

  it('copies the text and announces it for a while', async () => {
    vi.useFakeTimers()
    const writeText = vi.fn(() => Promise.resolve())
    stubClipboard(writeText)
    render(<Harness />)
    await click()
    expect(writeText).toHaveBeenCalledWith(TEXT)
    expect(screen.getByRole('status')).toHaveTextContent(COPIED_TEXT)
    expect(screen.getByRole('status')).toHaveAttribute('aria-live', 'polite')
    act(() => vi.advanceTimersByTime(COPIED_STATUS_MS))
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
  })

  it.each<[string, ((text: string) => Promise<void>) | undefined]>([
    ['rejects', () => Promise.reject(new Error('denied'))],
    ['is missing', undefined],
  ])('selects the text and asks for the shortcut when the clipboard API %s', async (_, writeText) => {
    stubClipboard(writeText)
    render(<Harness />)
    await click()
    expect(screen.getByRole('status')).toHaveTextContent(manualCopyText())
    expect(window.getSelection()?.toString()).toBe(TEXT)
  })

  it.each([
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)', 'Press ⌘C to copy'],
    ['Mozilla/5.0 (X11; Linux x86_64)', 'Press Ctrl+C to copy'],
  ])('names the platform shortcut for %s', (userAgent, want) => {
    expect(manualCopyText(userAgent)).toBe(want)
  })
})
