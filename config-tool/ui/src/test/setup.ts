import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { FakeProgressSocket, mockApi } from './api'

// jsdom does not lay out, so it has no scrollIntoView; Target calls it when a Review link focuses a field.
Element.prototype.scrollIntoView = () => {}
// Nor rectangles of a text range, which CodeMirror measures when a finding scrolls the Expert editor to its line.
Range.prototype.getClientRects = () => ({ length: 0, item: () => null, [Symbol.iterator]: [][Symbol.iterator] }) as unknown as DOMRectList
Range.prototype.getBoundingClientRect = () => new DOMRect()

// Every screen may call the API on mount; tests that care install their own answers.
beforeEach(() => mockApi())
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  FakeProgressSocket.nextOutcome = 'open'
})
