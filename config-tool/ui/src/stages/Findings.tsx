/** L2 findings: S7 Review's "Findings" section and the note S3 Foundations shows under a field. Neither blocks a step. */
import type { Finding } from '../api/render'
import type { Feature } from '../api/roles'
import { repositoryDocUrl } from '../links'
import { useStore } from '../state/context'
import { fieldLabel, isFocusId, overridesPath, type FeatureFieldId, type FieldId } from '../state/openQuestions'
import {
  findingKey,
  FINDINGS_HEADING,
  FINDINGS_HINT,
  GO_TO,
  goToLabel,
  openInExpertLabel,
  pathDetail,
  READ_MORE,
  SEVERITY_LABELS,
  stageName,
  templateLocation,
} from './findingsText'
import { OPEN_EXPERT } from './overridesText'
import { useCatalogueFeatures } from './useRoles'

function ReadMore({ finding }: { finding: Finding }) {
  if (finding.doc === '') return null
  return (
    <a href={repositoryDocUrl(finding.doc)} target="_blank" rel="noreferrer">
      {READ_MORE}
    </a>
  )
}

/** A finding under the field it points at: what breaks, then what to change. */
export function FindingNote({ finding, id }: { finding: Finding; id?: string }) {
  return (
    <p className={`finding ${finding.severity}`} id={id}>
      {SEVERITY_LABELS[finding.severity]}: {finding.consequence && <>{finding.consequence} </>}
      {finding.message} <ReadMore finding={finding} />
    </p>
  )
}

/** The link that takes Review to `field` on its stage. */
function GoTo({ field, features }: { field: FieldId | FeatureFieldId; features: readonly Feature[] }) {
  const { state, dispatch } = useStore()
  const label = fieldLabel(field, state.foundations, state.dependencies, state.questions, features)
  return (
    <button type="button" className="link" aria-label={goToLabel(label)} onClick={() => dispatch({ type: 'focusField', field })}>
      {GO_TO}
    </button>
  )
}

/** The link that opens the Expert editor with the cursor on the key. */
function OpenExpert({ path, line }: { path: string; line?: number }) {
  const { dispatch } = useStore()
  return (
    <button type="button" className="link" aria-label={openInExpertLabel(path)} onClick={() => dispatch({ type: 'openExpert', focus: { path, line } })}>
      {OPEN_EXPERT}
    </button>
  )
}

/** One finding as a list item, consequence first: a field and a related field go to their stage, a key opens Expert. */
export function FindingRow({ finding: f, features }: { finding: Finding; features: readonly Feature[] }) {
  const { state } = useStore()
  const field = isFocusId(f.field) ? f.field : undefined
  const key = overridesPath(f.field)
  const label = field ? fieldLabel(field, state.foundations, state.dependencies, state.questions, features) : (key ?? f.field)
  const related = f.related !== undefined && isFocusId(f.related) ? f.related : undefined
  const detail = pathDetail(f)
  const location = templateLocation(f)
  return (
    <li className={`finding ${f.severity}`}>
      <span className="severity">{SEVERITY_LABELS[f.severity]}</span>
      <span className="stage">{stageName(f.stage)}</span>
      {label && <span>{label}</span>}
      {f.consequence && <strong className="consequence">{f.consequence}</strong>}
      <span>{f.message}</span>
      {detail && <code>{detail}</code>}
      {location && <code>{location}</code>}
      <ReadMore finding={f} />
      {field && <GoTo field={field} features={features} />}
      {related && <GoTo field={related} features={features} />}
      {key !== undefined && <OpenExpert path={key} line={f.pathLine} />}
    </li>
  )
}

/** Review's section, rendered only when a rule holds. */
export function Findings({ findings }: { findings: readonly Finding[] }) {
  const features = useCatalogueFeatures()
  if (findings.length === 0) return null
  return (
    <div className="panel">
      <h3>{FINDINGS_HEADING}</h3>
      <p className="hint">{FINDINGS_HINT}</p>
      <ul className="open-questions">
        {findings.map((f) => (
          <FindingRow key={findingKey(f)} finding={f} features={features} />
        ))}
      </ul>
    </div>
  )
}
