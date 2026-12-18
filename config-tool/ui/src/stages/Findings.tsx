/** L2 findings: S7 Review's "Findings" section and the note S3 Foundations shows under a field. Neither blocks a step. */
import type { Finding } from '../api/render'
import { repositoryDocUrl } from '../links'
import { useStore } from '../state/context'
import { fieldLabel, isFieldId, type FieldId } from '../state/openQuestions'
import { schemaPath as schemaPathOf } from './expertMarks'
import { FINDINGS_HEADING, FINDINGS_HINT, READ_MORE, SEVERITY_LABELS, stageName } from './findingsText'
import { OPEN_EXPERT } from './overridesText'

function ReadMore({ finding }: { finding: Finding }) {
  if (finding.doc === '') return null
  return (
    <a href={repositoryDocUrl(finding.doc)} target="_blank" rel="noreferrer">
      {READ_MORE}
    </a>
  )
}

/** A finding under the field it points at. */
export function FindingNote({ finding, id }: { finding: Finding; id?: string }) {
  return (
    <p className={`finding ${finding.severity}`} id={id}>
      {SEVERITY_LABELS[finding.severity]}: {finding.message} <ReadMore finding={finding} />
    </p>
  )
}

/** The link that takes Review to `field` on its stage. */
function GoTo({ field }: { field: FieldId }) {
  const { state, dispatch } = useStore()
  const label = fieldLabel(field, state.foundations, state.dependencies, state.questions)
  return (
    <button type="button" className="link" aria-label={`Go to ${label}`} onClick={() => dispatch({ type: 'focusField', field })}>
      go ↗
    </button>
  )
}

/** The link that opens the Expert editor, where a schema finding marks its line. */
function OpenExpert({ path }: { path: string }) {
  const { dispatch } = useStore()
  return (
    <button type="button" className="link" aria-label={`Open ${path} in Expert`} onClick={() => dispatch({ type: 'openExpert' })}>
      {OPEN_EXPERT}
    </button>
  )
}

/** Review's section, rendered only when a rule holds; a finding with a related field links both, a schema finding the Expert view. */
export function Findings({ findings }: { findings: readonly Finding[] }) {
  const { state } = useStore()
  if (findings.length === 0) return null
  return (
    <div className="panel">
      <h3>{FINDINGS_HEADING}</h3>
      <p className="hint">{FINDINGS_HINT}</p>
      <ul className="open-questions">
        {findings.map((f) => {
          const field = isFieldId(f.field) ? f.field : undefined
          const schemaPath = schemaPathOf(f.field)
          const label = field ? fieldLabel(field, state.foundations, state.dependencies, state.questions) : (schemaPath ?? f.field)
          const related = f.related !== undefined && isFieldId(f.related) ? f.related : undefined
          return (
            <li key={`${f.rule} ${f.field} ${f.related ?? ''} ${f.message}`} className={`finding ${f.severity}`}>
              <span className="severity">{SEVERITY_LABELS[f.severity]}</span>
              <span className="stage">{stageName(f.stage)}</span>
              <span>{label}</span>
              <span>{f.message}</span>
              <ReadMore finding={f} />
              {field && <GoTo field={field} />}
              {related && <GoTo field={related} />}
              {schemaPath !== undefined && <OpenExpert path={schemaPath} />}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
