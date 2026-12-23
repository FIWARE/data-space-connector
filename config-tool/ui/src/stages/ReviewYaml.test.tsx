import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { DiffLine, RenderResult } from '../api/render'
import { BUNDLE_NAMES, NO_VALUES } from '../test/api'
import { ReviewYaml } from './ReviewYaml'
import { YAML_EMPTY, YAML_HEADING, YAML_UNCHANGED, YAML_VIEWS } from './validationText'

const VALUES = '# header\n# dsc-config:owned domain.base\ndomain: acme.org\nkeep: 1\n'
const OWNED_LINE = 3
const equal = (text: string, line: number, owned = false): DiffLine => ({ op: 'equal', text, oldLine: line, newLine: line, owned })

/** The generated file against a loaded one that lacked the header and held an old domain. */
const CHANGED: DiffLine[] = [
  { op: 'insert', text: '# header', oldLine: 0, newLine: 1, owned: false },
  { op: 'insert', text: '# dsc-config:owned domain.base', oldLine: 0, newLine: 2, owned: true },
  { op: 'delete', text: 'domain: old.org', oldLine: 1, newLine: 0, owned: false },
  { op: 'insert', text: 'domain: acme.org', oldLine: 0, newLine: 3, owned: true },
  { op: 'equal', text: 'keep: 1', oldLine: 2, newLine: 4, owned: false },
]
const UNCHANGED: DiffLine[] = VALUES.trimEnd().split('\n').map((text, i) => equal(text, i + 1, i + 1 === OWNED_LINE))

function result(valuesDiff: DiffLine[]): RenderResult {
  return {
    tree: { leaves: [] }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins: [], findings: [], secrets: [],
    values: VALUES, valuesDiff, owned: [{ start: 2, end: OWNED_LINE }], bundleNames: BUNDLE_NAMES,
  }
}

const pane = () => screen.getByLabelText(new RegExp(`^${YAML_HEADING}, `))
const lines = () => within(pane()).getAllByTestId('yaml-line')
const texts = () => lines().map((line) => line.textContent)
const show = (view: keyof typeof YAML_VIEWS) => userEvent.click(screen.getByRole('button', { name: YAML_VIEWS[view] }))

describe('ReviewYaml', () => {
  it.each<[string, RenderResult | undefined]>([
    ['no render', undefined],
    ['a render without a file', { ...result([]), ...NO_VALUES }],
  ])('says nothing is rendered yet for %s', (_, given) => {
    render(<ReviewYaml result={given} loaded={false} />)
    expect(screen.getByText(YAML_EMPTY)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: YAML_VIEWS.generated })).not.toBeInTheDocument()
  })

  it('numbers the generated file and highlights its owned lines', () => {
    render(<ReviewYaml result={result(CHANGED)} loaded />)
    expect(texts()).toEqual(['1# header', '2# dsc-config:owned domain.base', '3domain: acme.org', '4keep: 1'])
    expect(lines().map((line) => line.classList.contains('owned'))).toEqual([false, true, true, false])
  })

  it.each<[string, boolean, (keyof typeof YAML_VIEWS)[]]>([
    ['with a load', true, ['generated', 'diff', 'loaded']],
    ['without a load', false, ['generated', 'diff']],
  ])('offers its views %s', (_, loaded, want) => {
    render(<ReviewYaml result={result(CHANGED)} loaded={loaded} />)
    const views = within(screen.getByRole('group', { name: YAML_HEADING })).getAllByRole('button')
    expect(views.map((b) => b.textContent)).toEqual(want.map((v) => YAML_VIEWS[v]))
  })

  it('marks the diff per line and keeps the owned highlighting', async () => {
    render(<ReviewYaml result={result(CHANGED)} loaded />)
    await show('diff')
    expect(texts()).toEqual(['1+# header', '2+# dsc-config:owned domain.base', '1-domain: old.org', '3+domain: acme.org', '4 keep: 1'])
    expect(lines().map((line) => line.className)).toEqual([
      'yaml-line insert', 'yaml-line owned insert', 'yaml-line delete', 'yaml-line owned insert', 'yaml-line equal',
    ])
    expect(screen.queryByText(YAML_UNCHANGED)).not.toBeInTheDocument()
  })

  it('shows the loaded file without the inserted lines', async () => {
    render(<ReviewYaml result={result(CHANGED)} loaded />)
    await show('loaded')
    expect(texts()).toEqual(['1domain: old.org', '2keep: 1'])
    expect(lines().some((line) => line.classList.contains('owned'))).toBe(false)
  })

  it('says generating changes nothing when the diff holds only equal lines', async () => {
    render(<ReviewYaml result={result(UNCHANGED)} loaded />)
    await show('diff')
    expect(screen.getByText(YAML_UNCHANGED)).toBeInTheDocument()
  })

  it('falls back to the generated file once the load it showed is gone', async () => {
    const { rerender } = render(<ReviewYaml result={result(CHANGED)} loaded />)
    await show('loaded')
    rerender(<ReviewYaml result={result(CHANGED)} loaded={false} />)
    expect(texts()[0]).toBe('1# header')
  })
})
