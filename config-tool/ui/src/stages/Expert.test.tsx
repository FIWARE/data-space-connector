import { forEachDiagnostic } from '@codemirror/lint'
import { EditorView } from '@codemirror/view'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { ExpertSave, ExpertText } from '../api/expert'
import { REASON_REPLACES_LAYER, RefusalReason } from '../api/overrides'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { initialState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { mockApi, REPORT, type ExpertSaveBody, type FoundationFakes } from '../test/api'
import { refusalText, REPLACE_CONFIRM } from './advancedText'
import { Expert } from './Expert'
import {
  EDITOR_LABEL,
  HAND_HEADING,
  NOTHING_CHANGED,
  OWNED_TOOLTIP,
  refusalLine,
  RELOAD_LABEL,
  REMOVED_HEADING,
  RERENDERED_HEADING,
  SAVE_LABEL,
  STALE_TEXT,
  UNPLACED_HEADING,
  VALIDATE_LABEL,
  validateSummary,
} from './expertText'

const HTTP_CONFLICT = 409
const HTTP_UNPROCESSABLE = 422
const SCHEMA_VERSION = '10.24.6'
const COMPOSED = 'tracing:\n  enabled: true\nkeycloak:\n  replicas: 2\n'
const OWNED_LINE = 2
const FILE: ExpertText = { text: COMPOSED, sha256: 'b'.repeat(64), owned: [{ path: 'tracing.enabled', line: OWNED_LINE }], findings: [] }

function unchanged(file: ExpertText): ExpertSave {
  return { ...file, hand: [], removed: [], rerendered: [] }
}

function renderLoaded() {
  return render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], loaded: REPORT }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
}

function expertButton() {
  return within(screen.getByRole('navigation', { name: 'Stages' })).getByRole('button', { name: /Expert/ })
}

/** Mounts the Expert view over fakes; the returned list records every PUT /api/expert body. */
function renderExpert(fakes: FoundationFakes = {}) {
  const saves: ExpertSaveBody[] = []
  const save = fakes.saveExpert ?? ((body: ExpertSaveBody) => unchanged({ ...FILE, text: body.text }))
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, {
    expert: () => FILE,
    ...fakes,
    saveExpert: (body) => {
      saves.push(body)
      return save(body)
    },
  })
  render(
    <StoreProvider initial={{ ...initialState, loaded: REPORT }}>
      <Expert />
    </StoreProvider>,
  )
  return { saves, fetchMock }
}

/** The mounted editor's view, once the composed file arrived. */
async function editorView(): Promise<EditorView> {
  const content = await screen.findByRole('textbox', { name: EDITOR_LABEL })
  const view = EditorView.findFromDOM(content)
  if (!view) throw new Error('no editor view')
  return view
}

function diagnosticLines(view: EditorView): number[] {
  const lines: number[] = []
  forEachDiagnostic(view.state, (_, from) => lines.push(view.state.doc.lineAt(from).number))
  return lines
}

describe('Expert', () => {
  it('opens from the rail with the editor and the overrides', async () => {
    renderLoaded()
    expect(expertButton()).toBeEnabled()
    await userEvent.click(expertButton())
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Expert')
    expect(screen.getByRole('heading', { level: 3, name: 'Overrides (3)' })).toBeInTheDocument()
    expect(screen.getByText(/kept verbatim and written back in place/)).toBeInTheDocument()
    expect(screen.getByText(/Keys Helm ignores or cannot address/)).toBeInTheDocument()
    expect(await screen.findByRole('textbox', { name: EDITOR_LABEL })).toBeInTheDocument()
  })

  it('closes on a stage jump', async () => {
    renderLoaded()
    await userEvent.click(expertButton())
    await userEvent.click(screen.getByRole('button', { name: /1 Target/ }))
    expect(screen.getByRole('heading', { level: 1 })).not.toHaveTextContent('Expert')
  })

  it('mounts the editor with the composed text and marks the owned lines', async () => {
    const { fetchMock } = renderExpert()
    const view = await editorView()
    expect(view.state.sliceDoc()).toBe(COMPOSED)
    const owned = document.querySelectorAll('.cm-owned-line')
    expect(owned).toHaveLength(1)
    expect(owned[0]).toHaveAttribute('title', OWNED_TOOLTIP)
    expect(owned[0]).toHaveTextContent('enabled: true')
    const opened = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/expert'))
    expect(JSON.parse(String(opened?.[1]?.body))).toMatchObject({ sourceSha256: REPORT.sha256 })
  })

  it.each([
    ['LF', 'a: 1\nb:\n  c: 2\n'],
    ['CRLF', 'a: 1\r\nb:\r\n  c: 2\r\n'],
    ['BOM', '﻿a: 1\nb:\n  c: 2\n'],
  ])('saves an unchanged %s file byte for byte', async (_, text) => {
    const file = { ...FILE, text, owned: [] }
    const { saves } = renderExpert({ expert: () => file, saveExpert: () => unchanged(file) })
    const view = await editorView()
    expect(view.state.sliceDoc()).toBe(text)
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    expect(await screen.findByText(NOTHING_CHANGED)).toBeInTheDocument()
    expect(saves).toEqual([expect.objectContaining({ text, baseSha256: file.sha256, sourceSha256: REPORT.sha256 })])
  })

  it('saves the edited text and lists what changed', async () => {
    const edited = `${COMPOSED}marketplace:\n  replicas: 3\n`
    const { saves } = renderExpert({
      saveExpert: (body) => ({ ...unchanged({ ...FILE, text: body.text }), hand: ['marketplace.replicas'], removed: ['old.key'], rerendered: ['tracing.enabled'] }),
    })
    const view = await editorView()
    view.dispatch({ changes: { from: view.state.doc.length, insert: 'marketplace:\n  replicas: 3\n' } })
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    for (const heading of [HAND_HEADING, REMOVED_HEADING, RERENDERED_HEADING]) {
      expect(await screen.findByRole('heading', { level: 4, name: heading })).toBeInTheDocument()
    }
    expect(within(screen.getByRole('status')).getByText('marketplace.replicas')).toBeInTheDocument()
    expect(saves.map((s) => s.text)).toEqual([edited])
  })

  it('turns a schema finding into a diagnostic on its line', async () => {
    const line = 4
    renderExpert({
      expert: () => ({
        ...FILE,
        findings: [{ rule: 'schema', severity: 'error', layer: 'schema', stage: StageId.Review, field: 'overrides.keycloak.replicas', message: 'expected string', consequence: '', doc: '', line }],
      }),
    })
    const view = await editorView()
    await waitFor(() => expect(diagnosticLines(view)).toEqual([line]))
  })

  it.each([
    ['line 0', 0],
    ['no line', undefined],
  ])('lists a schema finding with %s under its key', async (_, line) => {
    const path = 'keycloak.replicas'
    const message = 'expected boolean'
    renderExpert({
      expert: () => ({
        ...FILE,
        findings: [{ rule: 'schema', severity: 'error', layer: 'schema', stage: StageId.Review, field: `overrides.${path}`, message, consequence: '', doc: '', line }],
      }),
    })
    const view = await editorView()
    expect(await screen.findByRole('heading', { level: 4, name: UNPLACED_HEADING })).toBeInTheDocument()
    expect(screen.getByText(`${path}: ${message}`)).toBeInTheDocument()
    expect(diagnosticLines(view)).toEqual([])
  })

  it('keeps a diagnostic on its shifted line through a refused save', async () => {
    const line = 4
    const inserted = 'a: 1\nb: 2\nc: 3\n'
    const shift = inserted.split('\n').length - 1
    renderExpert({
      expert: () => ({
        ...FILE,
        findings: [{ rule: 'schema', severity: 'error', layer: 'schema', stage: StageId.Review, field: 'overrides.keycloak.replicas', message: 'expected string', consequence: '', doc: '', line }],
      }),
      saveExpert: () => ({ status: HTTP_UNPROCESSABLE, body: { path: 'a', reason: RefusalReason.SecretKey, message: 'refused' } }),
    })
    const view = await editorView()
    await waitFor(() => expect(diagnosticLines(view)).toEqual([line]))
    view.dispatch({ changes: { from: 0, insert: inserted } })
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    await screen.findByRole('alert')
    expect(diagnosticLines(view)).toEqual([line + shift])
  })

  it('retries a failed compose', async () => {
    let tries = 0
    renderExpert({ expert: () => (++tries === 1 ? HTTP_UNPROCESSABLE : FILE) })
    await userEvent.click(await screen.findByRole('button', { name: RELOAD_LABEL }))
    expect((await editorView()).state.sliceDoc()).toBe(COMPOSED)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it.each([
    ['marks an error on a line of the text', 2, [2], 0],
    ['lists an error without a line (a chart default)', 0, [], 1],
  ])('validates the current text and %s', async (_, line, marked, unplaced) => {
    const error = { path: 'tracing.enabled', line, message: 'expected boolean' }
    let posted = ''
    renderExpert({
      validate: (text) => {
        posted = text
        return { schemaVersion: SCHEMA_VERSION, errors: [error] }
      },
    })
    const view = await editorView()
    await userEvent.click(screen.getByRole('button', { name: VALIDATE_LABEL }))
    expect(await screen.findByText(validateSummary(SCHEMA_VERSION, 1, unplaced))).toBeInTheDocument()
    expect(posted).toBe(COMPOSED)
    await waitFor(() => expect(diagnosticLines(view)).toEqual(marked))
    const listed = screen.queryByText(`${error.path}: ${error.message}`)
    if (unplaced > 0) expect(listed).toBeInTheDocument()
    else expect(listed).toBeNull()
  })

  it('shows a refused save with its reason sentence', async () => {
    const path = 'keycloak.adminPassword'
    renderExpert({
      saveExpert: () => ({ status: HTTP_UNPROCESSABLE, body: { path, reason: RefusalReason.SecretKey, message: 'refused' } }),
    })
    await editorView()
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    expect(await screen.findByRole('alert')).toHaveTextContent(refusalLine(path, refusalText(RefusalReason.SecretKey, 'refused')))
  })

  it('offers to reload the text after a stale save', async () => {
    const fresh = 'fresh: true\n'
    let opens = 0
    renderExpert({
      expert: () => (++opens === 1 ? FILE : { ...FILE, text: fresh, sha256: 'c'.repeat(64), owned: [] }),
      saveExpert: () => ({ status: HTTP_CONFLICT, body: { error: 'stale', text: fresh, sha256: 'c'.repeat(64) } }),
    })
    await editorView()
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    expect(await screen.findByRole('alert')).toHaveTextContent(STALE_TEXT)
    await userEvent.click(screen.getByRole('button', { name: RELOAD_LABEL }))
    await waitFor(async () => expect((await editorView()).state.sliceDoc()).toBe(fresh))
    expect(screen.queryByText(STALE_TEXT)).toBeNull()
  })

  it('confirms a save that replaces the loaded layer', async () => {
    let tries = 0
    const { saves } = renderExpert({
      saveExpert: (body) => (++tries === 1 ? { status: HTTP_CONFLICT, body: { error: 'replaces', reason: REASON_REPLACES_LAYER } } : unchanged({ ...FILE, text: body.text })),
    })
    await editorView()
    await userEvent.click(screen.getByRole('button', { name: SAVE_LABEL }))
    await userEvent.click(await screen.findByRole('button', { name: REPLACE_CONFIRM }))
    expect(await screen.findByText(NOTHING_CHANGED)).toBeInTheDocument()
    expect(saves.map((s) => s.replaceLoaded)).toEqual([undefined, true])
  })
})
