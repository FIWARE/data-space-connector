/** S4 Infrastructure: per dependency, how it is provided (three modes) and what the chosen mode asks (ADR 0026). */
import { Fragment, useEffect, useRef, useState } from 'react'
import type { Foundation } from '../api/foundations'
import { ModeId, type Dependency, type InfraQuestion, type Mode, type QuestionComponent, type QuestionRequirement } from '../api/infrastructure'
import { RefusalReason, type Refusal } from '../api/ownership'
import { fetchPrerequisites, type Prerequisite } from '../api/prerequisites'
import { toProfile } from '../api/profile'
import { fetchRender, type Finding, type Withheld } from '../api/render'
import { AskLater } from '../chrome/AskLater'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { useBundleDataError } from '../chrome/bundleData'
import { repositoryDocUrl } from '../links'
import { INFRA_SOURCE_DETECTED, INFRA_SOURCE_REFUSED, type InfraChoice } from '../state/answers'
import { useStore } from '../state/context'
import { checkAnswer, reservedRefs, textAnswer } from '../state/foundations'
import {
  activeMode,
  choiceOf,
  derivedValue,
  infraContext,
  infraId,
  pendingIngressQuestions,
  questionValue,
  shownDependencies,
  shownQuestions,
  type InfraContext,
} from '../state/infrastructure'
import { currentScanResult, reconfiguring } from '../state/scan'
import { fieldElementId, fieldStage, infraModeFieldId, infraQuestionFieldId } from '../state/openQuestions'
import { StageId } from '../state/stageIds'
import { AnswerField, ChoiceField, FieldNotes, type FieldBinding } from './AnswerField'
import { FindingNote } from './Findings'
import { describedBy, findingNoteId } from './foundationText'
import { RENDER_DEBOUNCE_MS } from './Foundations'
import { PrerequisitePanel } from './PrerequisitePanel'
import { ScanPanel } from './ScanPanel'
import { useRoles } from './useRoles'
import { useStageOwnership } from './useStageOwnership'
import { withheldCell } from './egressText'
import {
  aboutLink,
  COMPONENTS_HEADING,
  DECLARED_TEXT,
  COMPONENTS_HINT,
  DERIVED_BADGE,
  DERIVED_PENDING,
  detectedBadge,
  detectionLine,
  DEVELOPMENT_BADGE,
  excludesText,
  foreignControllerText,
  INFRASTRUCTURE_HEADING,
  KEEP_BUNDLED,
  LOADED_BUNDLED_BADGE,
  NO_DEPENDENCIES,
  otherReleaseText,
  PRODUCTION_LINK,
  pendingIngressesText,
  pendingKeyText,
  REFUSAL_LINK,
  REFUSED_BADGE,
  SECRETS_NOTE,
  secretKeysText,
  SWITCH_TO_CLUSTER,
  switchConfirmTitle,
  switchText,
  unverifiedText,
  USE_CLUSTER,
  WARNING_LINK,
  WARNING_PREFIX,
  WITHHELD_HEADING,
  writesListLabel,
  writesText,
} from './infrastructureText'

const NO_FINDINGS: readonly Finding[] = []
const NO_WITHHELD: readonly Withheld[] = []
const NO_PREREQUISITES: ReadonlyMap<string, Prerequisite> = new Map()
/** The dependency whose `bundled` mode also writes the fixed-name ClusterIssuers every participant issues from. */
const CERT_MANAGER_ID = 'certManager'

// The shared field components take a foundation; a question is shown through one that has no keys of its own.
function asFoundation(q: InfraQuestion, label: string, help: string): Foundation {
  return {
    id: q.id,
    stage: StageId.Infrastructure,
    type: q.type,
    group: 'platform',
    default: q.defaults[0]?.value ?? '',
    defaultWhen: null,
    prefix: '',
    options: q.options,
    label,
    help,
    doc: q.doc,
    targets: [],
    count: 0,
    components: [],
    features: [],
  }
}

/** What one question needs from its dependency's state. */
interface QuestionProps {
  dependency: string
  question: InfraQuestion
  choice: InfraChoice
  ctx: InfraContext
  findings: readonly Finding[]
  /** The row label; the question's own unless it is one row of a per-ingress group. */
  label: string
  help: string
  /** The values a cluster scan found, offered while the field stays a free entry. */
  suggestions?: readonly string[]
}

/** A read-only question: its derived value, never an input. */
function ReadOnlyField({ dependency, question, ctx, findings, label, help }: QuestionProps) {
  const field = infraQuestionFieldId(dependency, question.id)
  const id = fieldElementId(field)
  const own = findings.filter((f) => f.field === field)
  const derived = derivedValue(question, ctx)
  return (
    <div className="row">
      <label htmlFor={id}>{label}</label>
      {/* tabIndex lets a Review link focus the value. */}
      <output id={id} tabIndex={-1} aria-describedby={describedBy(id, undefined, own)}>
        {derived ?? <span className="hint">{DERIVED_PENDING}</span>}
      </output>
      {derived !== undefined && <span className="deliberate">{DERIVED_BADGE}</span>}
      <AskLater field={field} />
      <FieldNotes foundation={asFoundation(question, label, help)} id={id} own={own} />
    </div>
  )
}

/** One question of the active mode, asked with Stage 3's field components. A text question with a default shows the
 *  derived value until an edit differs from it, so it keeps following the answers it comes from. */
function QuestionField(props: QuestionProps) {
  const { dependency, question: q, choice, ctx, findings, label, help, suggestions } = props
  const { dispatch } = useStore()
  // Text typed that is not an answer (yet): empty, or the derived value typed back. Undefined shows the derived value.
  const [draft, setDraft] = useState<string | undefined>(undefined)
  if (q.readOnly) return <ReadOnlyField {...props} />
  const given = choice.answers[q.id]
  const binding: FieldBinding = {
    field: infraQuestionFieldId(dependency, q.id),
    value: q.type === 'choice' ? questionValue(q, choice, ctx) : textAnswer(given),
    error: given === undefined ? undefined : checkAnswer(q.type, given, q.options),
    set: (value) => dispatch({ type: 'setInfraAnswer', dependency, question: q.id, value }),
  }
  const foundation = asFoundation(q, label, help)
  if (q.type === 'choice') return <ChoiceField foundation={foundation} findings={findings} binding={binding} />
  const derived = derivedValue(q, ctx)
  if (q.defaults.length === 0) return <AnswerField foundation={foundation} findings={findings} binding={binding} suggestions={suggestions} />
  const change = (value: string) => {
    const same = value === derived
    setDraft(same ? undefined : value)
    binding.set(same ? '' : value)
  }
  const reset = () => {
    setDraft(undefined)
    binding.set('')
  }
  return (
    <AnswerField
      foundation={foundation}
      findings={findings}
      binding={binding}
      suggestions={suggestions}
      value={binding.value ?? draft ?? derived ?? ''}
      onChange={change}
      reset={binding.value !== undefined ? reset : undefined}
    >
      {binding.value === undefined && draft === undefined && derived !== undefined && <span className="deliberate">{DERIVED_BADGE}</span>}
    </AnswerField>
  )
}

/** The keys the Secret a question names must hold; a key an answer names shows that answer's live value. */
function RequirementNote({ dep, mode, requirement, ctx }: { dep: Dependency; mode: Mode; requirement: QuestionRequirement; ctx: InfraContext }) {
  const keys = requirement.keys.map((k) => {
    if (!k.answer) return k.source
    const label = mode.questions.find((q) => infraId(dep.id, q.id) === k.answer)?.label ?? k.answer
    return ctx.infra[k.answer] ?? pendingKeyText(label)
  })
  return (
    <p className="hint" role="note">
      {secretKeysText(keys, requirement.purpose)}
    </p>
  )
}

/** The shown perComponent questions grouped by their row, in row order. */
function componentRows(shown: readonly InfraQuestion[]): [QuestionComponent, InfraQuestion[]][] {
  const rows = new Map<string, [QuestionComponent, InfraQuestion[]]>()
  for (const q of shown) {
    if (!q.component) continue
    const row = rows.get(q.component.id) ?? [q.component, []]
    row[1].push(q)
    rows.set(q.component.id, row)
  }
  return [...rows.values()]
}

/** The active mode's shown questions: plain ones first, then each per-ingress question as one group of rows, then one
 *  row of fields per component with the row's note inline. */
function ModeQuestions({
  dep,
  mode,
  choice,
  ctx,
  findings,
  options,
}: {
  dep: Dependency
  mode: Mode
  choice: InfraChoice
  ctx: InfraContext
  findings: readonly Finding[]
  options?: Record<string, string[]>
}) {
  const shown = shownQuestions(mode, choice, ctx)
  const plain = shown.filter((q) => !q.ingress && !q.component)
  const components = componentRows(shown)
  // A column's help is the same in every row, so it is shown once above them.
  const columnHelp = [...new Set(shown.filter((q) => q.component && q.help).map((q) => q.help))]
  const perIngress = shown.filter((q) => q.ingress)
  const pending = pendingIngressQuestions(mode, choice, ctx)
  const group = perIngress[0] ?? pending[0]
  const props = (q: InfraQuestion) => ({ dependency: dep.id, question: q, choice, ctx, findings, suggestions: options?.[q.id] })
  // A question naming a Secret is followed by the keys that Secret must hold.
  const field = (q: InfraQuestion, label: string, help: string) => (
    <Fragment key={q.id}>
      <QuestionField {...props(q)} label={label} help={help} />
      {q.requirement && <RequirementNote dep={dep} mode={mode} requirement={q.requirement} ctx={ctx} />}
    </Fragment>
  )
  return (
    <>
      {plain.map((q) => field(q, q.label, q.help))}
      {group && (
        <div role="group" aria-labelledby={`${dep.id}-per-ingress`}>
          <h4 id={`${dep.id}-per-ingress`}>{group.label}</h4>
          <p className="hint">
            {group.help} {SECRETS_NOTE}
          </p>
          {perIngress.map((q) => field(q, q.ingress?.label ?? q.label, ''))}
          {pending.length > 0 && <p className="hint">{pendingIngressesText(pending.map((q) => q.ingress?.label ?? q.label))}</p>}
        </div>
      )}
      {components.length > 0 && (
        <div role="group" aria-labelledby={`${dep.id}-per-component`}>
          <h4 id={`${dep.id}-per-component`}>{COMPONENTS_HEADING}</h4>
          <p className="hint">
            {COMPONENTS_HINT} {columnHelp.join(' ')} {SECRETS_NOTE}
          </p>
          {components.map(([c, questions]) => {
            const headingId = `${dep.id}-component-${c.id}`
            return (
              <div key={c.id} className="component-row" role="group" aria-labelledby={headingId}>
                <h5 id={headingId}>{c.label}</h5>
                {c.note && (
                  <p className="hint" role="note">
                    {c.note}
                  </p>
                )}
                {questions.map((q) => field(q, q.label, ''))}
              </div>
            )
          })}
        </div>
      )}
    </>
  )
}

/** The reason lines of a refused `bundled`, preceded by the caveat of a refusal the scan could not verify. */
function RefusalNote({ dep, mode, refusal, id }: { dep: Dependency; mode: Mode; refusal: Refusal; id: string }) {
  const lines = refusal.reasons.flatMap((reason) => {
    switch (reason) {
      case RefusalReason.OtherRelease:
        return (refusal.releases ?? []).map(otherReleaseText)
      case RefusalReason.ForeignController:
        return (refusal.controllers ?? []).map((c) => foreignControllerText(dep.title, c))
      case RefusalReason.Declared:
        return [DECLARED_TEXT]
      default: {
        // A reason the UI does not know yet gets no line rather than a wrong one.
        const unknown: never = reason
        void unknown
        return []
      }
    }
  })
  return (
    <div className="hint" id={id} role="note">
      {!refusal.verified && <p>{unverifiedText(dep.title)}</p>}
      <ul>
        {lines.map((line) => (
          <li key={line}>{line}</li>
        ))}
      </ul>
      {mode.doc && (
        <a href={repositoryDocUrl(mode.doc)} target="_blank" rel="noreferrer">
          {REFUSAL_LINK}
        </a>
      )}
    </div>
  )
}

/** Switches a refused `bundled` to the cluster's one as a user edit; an unverified refusal asks first, because this
 *  release may be the one that installed it. */
function SwitchToCluster({ dep, verified }: { dep: Dependency; verified: boolean }) {
  const { dispatch } = useStore()
  const [confirming, setConfirming] = useState(false)
  const text = switchText(dep.title, dep.id === CERT_MANAGER_ID)
  const id = `${fieldElementId(infraModeFieldId(dep.id))}-switch`
  const switchMode = () => dispatch({ type: 'setInfraMode', dependency: dep.id, mode: ModeId.Cluster })
  return (
    <div className="hint">
      <span id={id}>{text}</span>{' '}
      <button type="button" aria-describedby={id} onClick={() => (verified ? switchMode() : setConfirming(true))}>
        {USE_CLUSTER}
      </button>
      {confirming && (
        <ConfirmDialog
          title={switchConfirmTitle(dep.title)}
          cancelLabel={KEEP_BUNDLED}
          confirmLabel={SWITCH_TO_CLUSTER}
          onCancel={() => setConfirming(false)}
          onConfirm={() => {
            setConfirming(false)
            switchMode()
          }}
        >
          <p>{unverifiedText(dep.title)}</p>
          <p>{text}</p>
        </ConfirmDialog>
      )}
    </div>
  )
}

/** What one dependency card shows; `prerequisite` is set while it is missing from the cluster. */
interface DependencyCardProps {
  dep: Dependency
  ctx: InfraContext
  findings: readonly Finding[]
  /** The last render's withheld elements; the card shows those its mode writes. */
  withheld: readonly Withheld[]
  /** A feature's title from the catalogue, its id until that has loaded. */
  featureTitle: (id: string) => string
  prerequisite?: Prerequisite
  /** Why `bundled` is refused; a verified refusal disables it. */
  refusal?: Refusal
  /** The loaded values file turns the dependency on while no choice of the user's is stored. */
  loadedBundled?: boolean
}

/** One dependency: its modes as a radio group with their notes, the chosen mode's warning, questions and keys. */
function DependencyCard({ dep, ctx, findings, withheld, featureTitle, prerequisite, refusal, loadedBundled }: DependencyCardProps) {
  const { state, dispatch } = useStore()
  const choice = choiceOf(state.answers.infrastructure, dep.id)
  // A tool's choice does not outrank a loaded switch: the server clears it, and the card shows the loaded bundled.
  const loaded = loadedBundled === true && (choice.mode === '' || choice.source !== undefined)
  const shownMode = loaded ? ModeId.Bundled : choice.mode
  const stored = activeMode(dep, choice)
  // Display only: the loaded bundled's warning and keys. Its questions stay hidden, because an answer under an
  // unset mode renders nothing and the loaded file's values stand.
  const mode = loaded ? activeMode(dep, { ...choice, mode: shownMode }) : stored
  const field = infraModeFieldId(dep.id)
  const id = fieldElementId(field)
  const legendId = `${id}-legend`
  // A finding on a field the card does not show (a hidden question, a whole row) appears with the mode's own.
  const fields = new Set<string>(stored ? shownQuestions(stored, choice, ctx).map((q) => infraQuestionFieldId(dep.id, q.id)) : [])
  const own = findings.filter((f) => f.field === field || (f.field.startsWith(`${field}.`) && !fields.has(f.field)))
  const scan = currentScanResult(state.answers, state.session)
  const detected = choice.source === INFRA_SOURCE_DETECTED
  const line = detected ? detectionLine(scan, dep.id) : undefined
  const ownBundled = loaded || (choice.mode === ModeId.Bundled && choice.source === undefined)
  // Other dependencies and egress write into the same lists, so an element counts only when this mode writes it.
  const blocked = mode ? withheld.filter((w) => mode.elements.some((e) => e.list === w.list && e.element === w.element)) : []
  return (
    <section className="panel" aria-labelledby={legendId}>
      {/* tabIndex lets a Review link focus the group. */}
      <fieldset id={id} tabIndex={-1} aria-describedby={describedBy(id, undefined, own)}>
        <legend id={legendId}>{dep.title}</legend>
        {detected && !loaded && (
          <p className="hint" role="note">
            <span className="badge">{detectedBadge(state.answers.target.context ?? '')}</span>
            {line && ` ${line}`}
          </p>
        )}
        {choice.source === INFRA_SOURCE_REFUSED && !loaded && (
          <p className="hint" role="note">
            <span className="badge">{REFUSED_BADGE}</span>
          </p>
        )}
        {loaded && (
          <p className="hint" role="note">
            <span className="badge">{LOADED_BUNDLED_BADGE}</span>
          </p>
        )}
        {dep.modes.map((m) => {
          const option = `${id}-${m.id}`
          const refused = m.id === ModeId.Bundled ? refusal : undefined
          const notes = [m.note && `${option}-note`, m.excludes.length > 0 && `${option}-excludes`, refused && `${option}-refused`]
            .filter(Boolean)
            .join(' ')
          return (
            <div key={m.id} className="choice">
              <input
                type="radio"
                id={option}
                name={id}
                value={m.id}
                checked={shownMode === m.id}
                disabled={refused?.verified}
                aria-describedby={notes || undefined}
                onChange={() => dispatch({ type: 'setInfraMode', dependency: dep.id, mode: m.id })}
              />
              <label htmlFor={option}>{m.label}</label>
              {m.note && (
                <span className="hint" id={`${option}-note`}>
                  {m.note}
                </span>
              )}
              {m.excludes.length > 0 && (
                <span className="hint" id={`${option}-excludes`}>
                  {excludesText(m.excludes.map(featureTitle))}
                </span>
              )}
              {refused && <RefusalNote dep={dep} mode={m} refusal={refused} id={`${option}-refused`} />}
              {m.development && <span className="badge">{DEVELOPMENT_BADGE}</span>}
              {m.development && m.productionDoc && (
                <a href={repositoryDocUrl(m.productionDoc)} target="_blank" rel="noreferrer">
                  {PRODUCTION_LINK}
                </a>
              )}
            </div>
          )
        })}
        {refusal && ownBundled && <SwitchToCluster dep={dep} verified={refusal.verified} />}
        <AskLater field={field} />
        {own.map((f) => (
          <FindingNote key={findingNoteId(id, f)} finding={f} id={findingNoteId(id, f)} />
        ))}
        <p className="hint" id={`${id}-help`}>
          {dep.help}{' '}
          {dep.doc && (
            <a href={repositoryDocUrl(dep.doc)} target="_blank" rel="noreferrer">
              {aboutLink(dep.title)}
            </a>
          )}
        </p>
      </fieldset>
      {mode?.warning && (
        <p className="hint" role="note">
          {WARNING_PREFIX} {mode.warning}{' '}
          {mode.doc && (
            <a href={repositoryDocUrl(mode.doc)} target="_blank" rel="noreferrer">
              {WARNING_LINK}
            </a>
          )}
        </p>
      )}
      {/* The answer may lag a mode change; only mode cluster ever needs an install. */}
      {prerequisite && stored?.id === ModeId.Cluster && <PrerequisitePanel prerequisite={prerequisite} />}
      {stored && <ModeQuestions dep={dep} mode={stored} choice={choice} ctx={ctx} findings={findings} options={scan?.suggestions[dep.id]?.options} />}
      {blocked.length > 0 && (
        <div role="note" aria-labelledby={`${id}-withheld`}>
          <p className="hint" id={`${id}-withheld`}>
            {WITHHELD_HEADING}
          </p>
          <ul className="targets">
            {blocked.map((w) => (
              <li key={`${w.list}/${w.element}`}>
                <code>{w.element}</code> {withheldCell(w.reason, w.list, w.foreignKey)}
              </li>
            ))}
          </ul>
        </div>
      )}
      {mode && mode.keys.length > 0 && (
        <details>
          <summary>{writesText(mode.keys.length)}</summary>
          <ul className="targets" aria-label={writesListLabel(mode.label)}>
            {mode.keys.map((k) => (
              <li key={k.path}>
                <code>{k.path}</code>
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}

/** The findings and withheld elements of the live render of the whole profile, re-rendered (debounced) whenever an
 *  answer changes. */
function useFindings(): { findings: readonly Finding[]; withheld: readonly Withheld[]; error?: string } {
  const { state } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const [result, setResult] = useState<{ findings: readonly Finding[]; withheld: readonly Withheld[]; error?: string }>({
    findings: NO_FINDINGS,
    withheld: NO_WITHHELD,
  })
  const { infrastructure, values } = state.answers
  const scan = currentScanResult(state.answers, state.session)
  const reconfigure = reconfiguring(state.answers, state.reconfigure)
  // Until the dependencies are known, toProfile cannot leave out a malformed answer and the server would refuse it.
  const ready = state.dependencies !== undefined

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!ready) return
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchRender(toProfile(latest.current), latest.current.loaded?.sha256, controller.signal, { scan, reconfigure }).then(
          (r) => {
            started.current = true
            setResult({ findings: r.findings, withheld: r.tree.withheld ?? NO_WITHHELD })
          },
          (err: Error) => controller.signal.aborted || setResult((prev) => ({ ...prev, error: err.message })),
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [infrastructure, values, scan, reconfigure, ready])
  return result
}

/** The missing prerequisites by dependency, re-fetched (debounced) whenever the choices, features, namespace or scan
 *  change. A failed request shows none: the recommendation never blocks the stage. */
function usePrerequisites(): ReadonlyMap<string, Prerequisite> {
  const { state } = useStore()
  const latest = useRef(state)
  const started = useRef(false)
  const [result, setResult] = useState(NO_PREREQUISITES)
  const { infrastructure, features, target } = state.answers
  const scan = currentScanResult(state.answers, state.session)
  const ready = state.dependencies !== undefined

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (!ready) return
    const controller = new AbortController()
    const timer = setTimeout(
      () =>
        fetchPrerequisites(toProfile(latest.current), scan, controller.signal).then(
          (list) => {
            started.current = true
            setResult(new Map(list.map((p) => [p.dependency, p])))
          },
          () => controller.signal.aborted || setResult(NO_PREREQUISITES),
        ),
      started.current ? RENDER_DEBOUNCE_MS : 0,
    )
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [infrastructure, features, target.namespace, scan, ready])
  return result
}

/** S4 Infrastructure screen. */
export function Infrastructure() {
  const { state, dispatch } = useStore()
  const error = useBundleDataError()
  const { findings, withheld, error: renderError } = useFindings()
  const prerequisites = usePrerequisites()
  const ownership = useStageOwnership()

  // A Review link may arrive before the dependencies, so the field is focused once its input exists.
  useEffect(() => {
    if (!state.focus || fieldStage(state.focus) !== StageId.Infrastructure) return
    const input = document.getElementById(fieldElementId(state.focus))
    if (!input) return
    input.scrollIntoView({ block: 'center' })
    input.focus({ preventScroll: true })
    dispatch({ type: 'focusDone' })
  }, [state.focus, state.dependencies, state.answers.infrastructure, dispatch])

  const { target } = state.answers
  const { catalogue } = useRoles(target.chart, target.chartVersion)
  const featureTitle = (id: string) => catalogue?.features.find((f) => f.id === id)?.title ?? id
  const ctx = infraContext(state.answers, state.foundations, reservedRefs(target), state.dependencies)
  const dependencies = state.dependencies && shownDependencies(state.dependencies, ctx)
  return (
    <section>
      <h1>{INFRASTRUCTURE_HEADING}</h1>
      {error && <p className="field-error">{error}</p>}
      <ScanPanel />
      {dependencies?.length === 0 && <p className="hint">{NO_DEPENDENCIES}</p>}
      {dependencies?.map((dep) => (
        <DependencyCard
          key={dep.id}
          dep={dep}
          ctx={ctx}
          findings={findings}
          withheld={withheld}
          featureTitle={featureTitle}
          prerequisite={prerequisites.get(dep.id)}
          refusal={ownership?.refusals[dep.id]}
          loadedBundled={ownership?.loadedBundled.includes(dep.id)}
        />
      ))}
      {renderError && (
        <p className="field-error" role="alert">
          {renderError}
        </p>
      )}
    </section>
  )
}
