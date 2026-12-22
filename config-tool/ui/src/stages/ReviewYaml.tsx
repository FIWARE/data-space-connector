/** S7 Review's YAML pane: the file Generate writes with its owned runs highlighted, its diff, and the loaded file. */
import { useState } from 'react'
import type { DiffLine, LineRange, RenderResult } from '../api/render'
import { YAML_EMPTY, YAML_HEADING, YAML_OWNED_HINT, YAML_UNCHANGED, YAML_VIEWS } from './validationText'

type View = keyof typeof YAML_VIEWS

const DIFF_MARK: Record<DiffLine['op'], string> = { equal: ' ', delete: '-', insert: '+' }

function ownedLines(ranges: readonly LineRange[]): Set<number> {
  const lines = new Set<number>()
  for (const { start, end } of ranges) for (let line = start; line <= end; line++) lines.add(line)
  return lines
}

/** One numbered line; `mark` is the diff column, empty outside the diff. */
function Line({ number, text, owned, op, mark }: { number: number; text: string; owned: boolean; op?: DiffLine['op']; mark?: string }) {
  return (
    <div className={['yaml-line', owned ? 'owned' : '', op ?? ''].filter(Boolean).join(' ')} data-testid="yaml-line">
      <span className="no">{number}</span>
      {mark !== undefined && <span className="mark">{mark}</span>}
      <span className="text">{text}</span>
    </div>
  )
}

/** The pane over one render; shows nothing until the render carries a file. */
export function ReviewYaml({ result, loaded }: { result?: RenderResult; loaded: boolean }) {
  const [view, setView] = useState<View>('generated')
  const values = result?.values ?? ''
  const diff = result?.valuesDiff ?? []
  const owned = ownedLines(result?.owned ?? [])
  const views = (Object.keys(YAML_VIEWS) as View[]).filter((v) => loaded || v !== 'loaded')
  const shown = views.includes(view) ? view : 'generated'
  const lines = values === '' ? [] : values.replace(/\n$/, '').split('\n')

  return (
    <div className="panel">
      <h3>{YAML_HEADING}</h3>
      {values === '' ? (
        <p className="hint">{YAML_EMPTY}</p>
      ) : (
        <>
          <div className="tabs" role="group" aria-label={YAML_HEADING}>
            {views.map((v) => (
              <button key={v} type="button" className="sec" aria-pressed={v === shown} onClick={() => setView(v)}>
                {YAML_VIEWS[v]}
              </button>
            ))}
          </div>
          <p className="hint">{YAML_OWNED_HINT}</p>
          {shown === 'diff' && diff.every((line) => line.op === 'equal') && <p className="info">{YAML_UNCHANGED}</p>}
          <pre className="yaml-pane" aria-label={`${YAML_HEADING}, ${YAML_VIEWS[shown]}`}>
            {shown === 'generated' && lines.map((text, i) => <Line key={i} number={i + 1} text={text} owned={owned.has(i + 1)} />)}
            {shown === 'diff' &&
              diff.map((line, i) => <Line key={i} number={line.newLine || line.oldLine} text={line.text} owned={line.owned} op={line.op} mark={DIFF_MARK[line.op]} />)}
            {shown === 'loaded' &&
              diff.filter((line) => line.op !== 'insert').map((line) => <Line key={line.oldLine} number={line.oldLine} text={line.text} owned={false} />)}
          </pre>
        </>
      )}
    </div>
  )
}
