/** S5 Features: one toggle per feature of the target chart, grouped by capability, starting from the role preset;
 *  a toggle that turns others off or overrides the values file is previewed until confirmed (ADR 0028, 0042, 0043). */
import { useEffect, useRef, useState } from 'react'
import { fetchFeatures, type FeatureChoice, type FeatureToggle } from '../api/features'
import { toProfile, type FeatureState, type Profile } from '../api/profile'
import { recommends, type Feature, type FeatureChange, type Role as RoleDef } from '../api/roles'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { currentPages, needsConfiguration } from '../state/configuration'
import { featureFieldId, fieldElementId, fieldStage, pageOpenCount } from '../state/openQuestions'
import { repositoryDocUrl } from '../links'
import { useStore } from '../state/context'
import { deliberateLabel } from '../state/deliberate'
import type { AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { NEEDS_CONFIGURATION } from './configurationText'
import { DerivedAnswers } from './DerivedAnswers'
import {
  badgeText,
  conflictText,
  counterText,
  dependantsText,
  excludedText,
  explanationText,
  groupTitle,
  keptText,
  knockOnText,
  needConfigurationText,
  needsText,
  onBecauseText,
  overrideText,
  QUESTIONS_LEGEND,
  questionsMarker,
  turnOffAllLabel,
  turnOffTitle,
  turnOnLabel,
  turnOnTitle,
  unmetNeedText,
} from './featuresText'
import { useRoles } from './useRoles'

/** Id of the features-on counter, a live region of its own next to the per-row explanation regions. */
export const COUNTER_ID = 'features-counter'
/** Id of the counter of on features whose Stage 6 page needs configuration. */
export const NEED_CONFIGURATION_ID = 'features-need-configuration'

/** Heading of the stage. */
export const FEATURES_HEADING = 'Which features should this connector run?'
/** Lede under the heading: the preset is where the toggles start, not a limit. */
export const FEATURES_LEDE = 'Your role decides where each feature starts. Every toggle stays yours to change.'
/** Hint shown before a role is picked, followed by a link to step 2. */
export const NO_ROLE_HINT = 'Features start from a role preset. Pick a role on'
/** Hint under the loaded file's answers while no role is picked; with a role the toggles show them instead. */
export const NO_ROLE_ANSWERS_HINT = 'Shown read-only until a role is picked. The choices of your values file then show up in the toggles.'
/** Text of the link to step 2 in the hint. */
export const NO_ROLE_LINK = 'step 2'
/** Text of the button that discloses the values keys a feature owns and writes. */
export const KEYS_TOGGLE = 'Values keys'
/** Heading of the subtrees a feature owns in its disclosure. */
export const OWNS_HEADING = 'Owns'
/** Heading of the leaves a feature writes in its disclosure. */
export const WRITES_HEADING = 'Writes while on'
/** Heading of the leaves a feature writes while it is off, which overrides the chart default. */
export const WRITES_OFF_HEADING = 'Writes while off'
/** The confirm dialog's default answer. */
export const KEEP_ON = 'Keep it on'
/** The confirm dialog's answer that turns the feature off. */
export const TURN_OFF = 'Turn it off'
/** The confirm dialog's answer that leaves everything as it was, when nothing recommended is at stake. */
export const CANCEL = 'Cancel'
/** Text of the link to Stage 4 under an excluded feature or an unmet need. */
export const EXCLUDED_LINK = 'Stage 4'

/** A toggle whose preview waits for the user's answer; `recommended` marks one that turns off a recommended feature. */
interface Asking {
  feature: Feature
  toggle: FeatureToggle
  consent: FeatureChange[]
  recommended: boolean
}

/** Changes grouped by their direct cause, in the order the first of each appears. */
function byCause(changes: readonly FeatureChange[]): [string, FeatureChange[]][] {
  const groups = new Map<string, FeatureChange[]>()
  for (const c of changes) groups.set(c.because, [...(groups.get(c.because) ?? []), c])
  return [...groups]
}

function withoutKey(errors: Record<string, string>, key: string): Record<string, string> {
  return Object.fromEntries(Object.entries(errors).filter(([id]) => id !== key))
}

function shownValue(value: unknown): string {
  return typeof value === 'string' ? value : JSON.stringify(value)
}

/** The values keys a feature owns and the leaves it writes, behind a button that starts closed. */
function KeysDisclosure({ feature }: { feature: Feature }) {
  const [expanded, setExpanded] = useState(false)
  const offRenders = feature.renders.filter((r) => r.whenDisabled === 'render')
  if (feature.keys.length + feature.renders.length === 0) return null
  const id = `feature-${feature.id}-keys`
  return (
    <div className="keys">
      <button type="button" className="link" aria-label={`${KEYS_TOGGLE} of ${feature.title}`} aria-expanded={expanded} aria-controls={id} onClick={() => setExpanded(!expanded)}>
        {KEYS_TOGGLE} {expanded ? '▾' : '▸'}
      </button>
      {expanded && (
        <div id={id}>
          {feature.keys.length > 0 && (
            <>
              <p className="hint">{OWNS_HEADING}</p>
              <ul>
                {feature.keys.map((key) => (
                  <li key={key}>
                    <code>{key}</code>
                  </li>
                ))}
              </ul>
            </>
          )}
          {feature.renders.length > 0 && (
            <>
              <p className="hint">{WRITES_HEADING}</p>
              <ul>
                {feature.renders.map((r) => (
                  <li key={r.path}>
                    <code>
                      {r.path}: {shownValue(r.value)}
                    </code>
                  </li>
                ))}
              </ul>
            </>
          )}
          {offRenders.length > 0 && (
            <>
              <p className="hint">{WRITES_OFF_HEADING}</p>
              <ul>
                {offRenders.map((r) => (
                  <li key={r.path}>
                    <code>
                      {r.path}: {shownValue(r.off)}
                    </code>
                  </li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}
    </div>
  )
}

/** One checkbox with its badge; a preset locks nothing, so it is disabled only while a Stage 4 mode excludes it. */
function FeatureRow({
  feature,
  choice,
  role,
  needs,
  dependencyTitle,
  requiredBy,
  explanation,
  error,
  needsConfiguration,
  openQuestions,
  onToggle,
  onStage4,
}: {
  feature: Feature
  choice: FeatureChoice
  role: RoleDef
  /** Titles of the Stage 4 dependencies the feature uses. */
  needs: readonly string[]
  /** Title of a Stage 4 dependency by its id. */
  dependencyTitle: (id: string) => string
  /** Titles of the on features that require this one. */
  requiredBy: readonly string[]
  /** What the last toggle of this feature changed and why; absent when it changed nothing else. */
  explanation?: string
  error?: string
  /** Whether the feature is on and its Stage 6 page still needs configuration. */
  needsConfiguration: boolean
  /** Open questions on the feature's Stage 6 page; absent while it is off or its page has no questions. */
  openQuestions?: number
  onToggle: () => void
  onStage4: () => void
}) {
  const id = `feature-${feature.id}`
  // The excluded hint already names a mode that excludes the feature, so its `excluded` need would repeat it.
  const unmet = choice.needs.filter((need) => !need.met && !(need.reason === 'excluded' && need.dependency === choice.excludedBy))
  const dependency = choice.source === 'dependency' && choice.enabled
  const described = [
    `${id}-badge`,
    `${id}-summary`,
    choice.deliberate && `${id}-marker`,
    dependency && `${id}-because`,
    choice.excludedBy && `${id}-excluded`,
    ...unmet.map((need) => `${id}-needs-${need.dependency}`),
  ]
    .filter(Boolean)
    .join(' ')
  return (
    <div className="feature">
      <label className="mode">
        <input
          type="checkbox"
          id={fieldElementId(featureFieldId(feature.id))}
          checked={choice.enabled}
          disabled={choice.excludedBy !== undefined}
          onChange={onToggle}
          aria-labelledby={`${id}-title`}
          aria-describedby={described}
        />
        <span className="txt">
          <span className="feature-head">
            {needsConfiguration && (
              <span className="st open" title={NEEDS_CONFIGURATION} aria-label={NEEDS_CONFIGURATION}>
                ●
              </span>
            )}
            <strong id={`${id}-title`}>{feature.title}</strong>
            <span className="badge" id={`${id}-badge`}>
              {[badgeText(choice.offer, role.title), needs.length > 0 && needsText(needs)].filter(Boolean).join(' · ')}
            </span>
            {openQuestions !== undefined && <span className="questions">{questionsMarker(openQuestions)}</span>}
          </span>
          <span id={`${id}-summary`}>{feature.summary}</span>
          {choice.deliberate && (
            <span className="deliberate" id={`${id}-marker`}>
              {deliberateLabel(choice, role.title)}
            </span>
          )}
          {dependency && (
            <span className="deliberate" id={`${id}-because`}>
              {onBecauseText(requiredBy)}
            </span>
          )}
        </span>
      </label>
      <KeysDisclosure feature={feature} />
      {choice.excludedBy && (
        <p className="hint" id={`${id}-excluded`}>
          {excludedText(choice.excludedBy)} (
          <button type="button" className="link" onClick={onStage4}>
            {EXCLUDED_LINK}
          </button>
          )
        </p>
      )}
      {unmet.map((need) => (
        <p className="hint" key={need.dependency} id={`${id}-needs-${need.dependency}`}>
          {unmetNeedText(dependencyTitle(need.dependency), need.reason)} (
          <button type="button" className="link" onClick={onStage4}>
            {EXCLUDED_LINK}
          </button>
          )
        </p>
      ))}
      {/* Stays mounted so screen readers announce the text when it changes. */}
      <p className="hint" role="status" id={`${id}-explanation`}>
        {explanation}
      </p>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}

/** The catalogue's groups in display order, then any group it does not list, so no feature goes unshown. */
function groupOrder(groups: readonly string[], features: readonly Feature[]): string[] {
  return [...new Set([...groups, ...features.map((f) => f.group)])]
}

function profileOf(state: AppState, features: Record<string, FeatureState>): Profile {
  return { ...toProfile(state), features }
}

/** One dialog for every consequence of a toggle: the cost of turning off a recommended feature, the dependants that
 *  go off with it, the features a conflict turns off and the values-file toggles it overrides. */
function ToggleDialog({
  asking,
  role,
  title,
  onCancel,
  onConfirm,
}: {
  asking: Asking
  role: RoleDef
  title: (id: string) => string
  onCancel: () => void
  onConfirm: () => void
}) {
  const { feature, toggle, consent, recommended } = asking
  const titles = (changes: readonly FeatureChange[]) => changes.map((c) => title(c.feature))
  if (!toggle.enabled) {
    const dependants = consent.filter((c) => !c.on)
    return (
      <ConfirmDialog
        title={turnOffTitle(feature.title)}
        cancelLabel={recommended || dependants.length === 0 ? KEEP_ON : CANCEL}
        confirmLabel={dependants.length > 0 ? turnOffAllLabel(dependants.length + 1) : TURN_OFF}
        onCancel={onCancel}
        onConfirm={onConfirm}
      >
        {recommended && <p>{feature.consequence || feature.summary}</p>}
        {dependants.length > 0 && (
          <>
            <p>{dependantsText(titles(dependants))}</p>
            <p>{keptText(dependants.length)}</p>
          </>
        )}
        {recommended && (
          <p className="hint">
            <a href={repositoryDocUrl(role.docs)} target="_blank" rel="noreferrer">
              What the {role.title} role needs ↗
            </a>
          </p>
        )}
      </ConfirmDialog>
    )
  }
  const lines = [
    ...byCause(consent.filter((c) => c.relation === 'conflicts')).map(([because, cs]) => conflictText(title(because), titles(cs))),
    ...consent.filter((c) => c.relation === 'requires' && c.on).map((c) => overrideText(title(c.feature), title(c.because), feature.title)),
    ...byCause(consent.filter((c) => c.relation === 'requiredBy')).map(([because, cs]) => knockOnText(titles(cs), title(because), feature.title)),
  ]
  return (
    <ConfirmDialog title={turnOnTitle(feature.title)} cancelLabel={CANCEL} confirmLabel={turnOnLabel(feature.title)} onCancel={onCancel} onConfirm={onConfirm}>
      {lines.map((line) => (
        <p key={line}>{line}</p>
      ))}
    </ConfirmDialog>
  )
}

/** The toggle list once a role is picked. */
function FeatureList({ roleId }: { roleId: string }) {
  const { state, dispatch } = useStore()
  const { chart, chartVersion } = state.answers.target
  const { catalogue, error: rolesError } = useRoles(chart, chartVersion)
  const [choices, setChoices] = useState<FeatureChoice[]>()
  const [loadError, setLoadError] = useState<string>()
  const [refused, setRefused] = useState<Record<string, string>>({})
  const [queued, setQueued] = useState(0)
  const [asking, setAsking] = useState<Asking>()
  const [explained, setExplained] = useState<{ feature: string; changes: FeatureChange[] }>()
  const latest = useRef(state)
  // Each request carries the whole profile, so the next one starts from the previous response, not from the render.
  const features = useRef(state.answers.features)
  const queue = useRef(Promise.resolve())
  const depth = useRef(0)
  // Bumped when a dialog opens, so toggles queued behind its preview cannot change the state the dialog asks about.
  const generation = useRef(0)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  useEffect(() => {
    latest.current = state
    // While toggles are queued the last response is ahead of the store.
    if (depth.current === 0) features.current = state.answers.features
  }, [state])

  useEffect(() => {
    fetchFeatures(profileOf(latest.current, features.current), latest.current.loaded?.sha256).then(
      (result) => mounted.current && setChoices(result.choices),
      (err: Error) => mounted.current && setLoadError(err.message),
    )
  }, [])

  // A finding's link may arrive before the choices, so the toggle is focused once it exists.
  useEffect(() => {
    if (!state.focus || fieldStage(state.focus, state.questions) !== StageId.Features) return
    const input = document.getElementById(fieldElementId(state.focus))
    if (!input) return
    input.scrollIntoView({ block: 'center' })
    input.focus({ preventScroll: true })
    dispatch({ type: 'focusDone' })
  }, [state.focus, state.questions, choices, catalogue, dispatch])

  // A preview that needs consent, or any toggle `ask` marks, changes nothing until the dialog confirms and re-sends it.
  const send = (feature: Feature, toggle: FeatureToggle, ask = false) => {
    depth.current += 1
    setQueued((n) => n + 1)
    setExplained(undefined)
    setRefused((errors) => withoutKey(errors, toggle.feature))
    const sentIn = generation.current
    queue.current = queue.current.then(async () => {
      // A response after the stage was left must not change a configuration started since; the rest of the queue ends.
      if (!mounted.current) return
      try {
        if (sentIn !== generation.current) return
        const result = await fetchFeatures(profileOf(latest.current, features.current), latest.current.loaded?.sha256, toggle)
        if (!mounted.current) return
        const resolution = result.resolution
        if (!toggle.confirm && (ask || resolution?.needsConsent)) {
          generation.current += 1
          setAsking({ feature, toggle, consent: resolution?.consent ?? [], recommended: ask })
          return
        }
        features.current = result.profile.features ?? {}
        setChoices(result.choices)
        dispatch({ type: 'featuresChanged', features: features.current })
        if (resolution && resolution.changes.length > 0) setExplained({ feature: toggle.feature, changes: resolution.changes })
      } catch (err) {
        if (mounted.current) setRefused((errors) => ({ ...errors, [toggle.feature]: (err as Error).message }))
      } finally {
        depth.current -= 1
        if (mounted.current) setQueued((n) => n - 1)
      }
    })
  }

  const role = catalogue?.roles.find((r) => r.id === roleId)
  const error = rolesError ?? loadError
  if (error) return <p className="field-error">{error}</p>
  if (!role || !catalogue || !choices) return null

  const toggle = (feature: Feature, choice: FeatureChoice) =>
    send(feature, { feature: feature.id, enabled: !choice.enabled }, choice.enabled && recommends(choice.offer))
  const titled = choices.flatMap((choice) => {
    const feature = catalogue.features.find((f) => f.id === choice.id)
    return feature ? [{ feature, choice }] : []
  })

  const titleOf = (dependency: string) => state.dependencies?.find((d) => d.id === dependency)?.title ?? dependency
  const featureTitle = (id: string) => catalogue.features.find((f) => f.id === id)?.title ?? id
  const on = choices.filter((choice) => choice.enabled).length
  // The pages lag a toggle until they are re-listed, so a feature just turned off must not keep its dot or marker.
  const enabled = new Set(choices.filter((choice) => choice.enabled).map((choice) => choice.id))
  const pages = currentPages(state.pages, state.questions, state.answers.values).filter(
    (p) => enabled.has(p.feature) && p.questions.length > 0,
  )
  const pending = new Set(pages.filter(needsConfiguration).map((p) => p.feature))
  const open = new Map(pages.map((p) => [p.feature, pageOpenCount(state, p)]))
  const anyOpen = [...open.values()].some((n) => n > 0)

  return (
    <div role="group" aria-label="Features" aria-busy={queued > 0}>
      {groupOrder(catalogue.groups, titled.map(({ feature }) => feature)).map((group) => {
        const rows = titled.filter(({ feature }) => feature.group === group)
        if (rows.length === 0) return null
        const headingId = `features-group-${group}`
        return (
          <div key={group} className="panel" role="group" aria-labelledby={headingId}>
            <h3 id={headingId}>{groupTitle(group)}</h3>
            <div className="modes">
              {rows.map(({ feature, choice }) => (
                <FeatureRow
                  key={feature.id}
                  feature={feature}
                  choice={choice}
                  role={role}
                  needs={feature.needs.map(titleOf)}
                  dependencyTitle={titleOf}
                  requiredBy={(choice.requiredBy ?? []).map(featureTitle)}
                  explanation={explained?.feature === feature.id ? explanationText(explained.changes, featureTitle) : undefined}
                  error={refused[feature.id]}
                  needsConfiguration={pending.has(feature.id)}
                  openQuestions={open.get(feature.id)}
                  onToggle={() => toggle(feature, choice)}
                  onStage4={() => dispatch({ type: 'goTo', stage: StageId.Infrastructure })}
                />
              ))}
            </div>
          </div>
        )
      })}
      <p className="hint" role="status" id={COUNTER_ID}>
        {counterText(on, choices.length)}
      </p>
      <p className="hint" role="status" id={NEED_CONFIGURATION_ID}>
        {pending.size > 0 && needConfigurationText(pending.size)}
      </p>
      {anyOpen && <p className="hint">{QUESTIONS_LEGEND}</p>}
      {asking && (
        <ToggleDialog
          asking={asking}
          role={role}
          title={featureTitle}
          onCancel={() => setAsking(undefined)}
          onConfirm={() => {
            setAsking(undefined)
            send(asking.feature, { ...asking.toggle, confirm: true })
          }}
        />
      )}
    </div>
  )
}

/** S5 Features screen. */
export function Features() {
  const { state, dispatch } = useStore()
  const roleId = state.answers.role
  return (
    <section>
      <h1>{FEATURES_HEADING}</h1>
      <p className="lede">{FEATURES_LEDE}</p>
      {roleId ? (
        // The choices are fetched once per list, so a role change (e.g. an opened profile) starts a fresh one.
        <FeatureList key={roleId} roleId={roleId} />
      ) : (
        <>
          <p className="hint">
            {NO_ROLE_HINT}{' '}
            <button type="button" className="link" onClick={() => dispatch({ type: 'goTo', stage: StageId.Role })}>
              {NO_ROLE_LINK}
            </button>
            .
          </p>
          <DerivedAnswers stage={StageId.Features} hint={NO_ROLE_ANSWERS_HINT} />
        </>
      )}
    </section>
  )
}
