/** S5 Features: one toggle per feature of the target chart, grouped by capability, starting from the role preset
 *  (ADR 0018, 0032). */
import { useEffect, useRef, useState } from 'react'
import { fetchFeatures, type FeatureChoice, type FeatureToggle } from '../api/features'
import { toProfile, type FeatureState, type Profile } from '../api/profile'
import { recommends, type Feature, type Role as RoleDef } from '../api/roles'
import { ConfirmDialog } from '../chrome/ConfirmDialog'
import { repositoryDocUrl } from '../links'
import { useStore } from '../state/context'
import { deliberateLabel } from '../state/deliberate'
import type { AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { DerivedAnswers } from './DerivedAnswers'
import { badgeText, counterText, excludedText, groupTitle, needsText, QUESTIONS_LEGEND, questionsMarker } from './featuresText'
import { useRoles } from './useRoles'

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
/** Text of the link to Stage 4 under an excluded feature. */
export const EXCLUDED_LINK = 'Stage 4'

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
  error,
  onToggle,
  onStage4,
}: {
  feature: Feature
  choice: FeatureChoice
  role: RoleDef
  /** Titles of the Stage 4 dependencies the feature uses. */
  needs: readonly string[]
  error?: string
  onToggle: () => void
  onStage4: () => void
}) {
  const id = `feature-${feature.id}`
  const described = [`${id}-badge`, `${id}-summary`, choice.deliberate && `${id}-marker`, choice.excludedBy && `${id}-excluded`]
    .filter(Boolean)
    .join(' ')
  return (
    <div className="feature">
      <label className="mode">
        <input
          type="checkbox"
          checked={choice.enabled}
          disabled={choice.excludedBy !== undefined}
          onChange={onToggle}
          aria-labelledby={`${id}-title`}
          aria-describedby={described}
        />
        <span className="txt">
          <span className="feature-head">
            <strong id={`${id}-title`}>{feature.title}</strong>
            <span className="badge" id={`${id}-badge`}>
              {[badgeText(choice.offer, role.title), needs.length > 0 && needsText(needs)].filter(Boolean).join(' · ')}
            </span>
            {feature.questions > 0 && <span className="questions">{questionsMarker(feature.questions)}</span>}
          </span>
          <span id={`${id}-summary`}>{feature.summary}</span>
          {choice.deliberate && (
            <span className="deliberate" id={`${id}-marker`}>
              {deliberateLabel(choice, role.title)}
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

/** The toggle list once a role is picked. */
function FeatureList({ roleId }: { roleId: string }) {
  const { state, dispatch } = useStore()
  const { chart, chartVersion } = state.answers.target
  const { catalogue, error: rolesError } = useRoles(chart, chartVersion)
  const [choices, setChoices] = useState<FeatureChoice[]>()
  const [loadError, setLoadError] = useState<string>()
  const [refused, setRefused] = useState<Record<string, string>>({})
  const [queued, setQueued] = useState(0)
  const [confirming, setConfirming] = useState<Feature>()
  const latest = useRef(state)
  // Each request carries the whole profile, so the next one starts from the previous response, not from the render.
  const features = useRef(state.answers.features)
  const queue = useRef(Promise.resolve())
  const depth = useRef(0)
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

  const send = (toggle: FeatureToggle) => {
    depth.current += 1
    setQueued((n) => n + 1)
    setRefused((errors) => withoutKey(errors, toggle.feature))
    queue.current = queue.current.then(async () => {
      // A response after the stage was left must not change a configuration started since; the rest of the queue ends.
      if (!mounted.current) return
      try {
        const result = await fetchFeatures(profileOf(latest.current, features.current), latest.current.loaded?.sha256, toggle)
        if (!mounted.current) return
        features.current = result.profile.features ?? {}
        setChoices(result.choices)
        dispatch({ type: 'featuresChanged', features: features.current })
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

  const toggle = (feature: Feature, choice: FeatureChoice) => {
    if (choice.enabled && recommends(choice.offer)) setConfirming(feature)
    else send({ feature: feature.id, enabled: !choice.enabled })
  }
  const titled = choices.flatMap((choice) => {
    const feature = catalogue.features.find((f) => f.id === choice.id)
    return feature ? [{ feature, choice }] : []
  })

  const titleOf = (dependency: string) => state.dependencies?.find((d) => d.id === dependency)?.title ?? dependency
  const on = choices.filter((choice) => choice.enabled).length
  const anyQuestions = titled.some(({ feature }) => feature.questions > 0)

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
                  error={refused[feature.id]}
                  onToggle={() => toggle(feature, choice)}
                  onStage4={() => dispatch({ type: 'goTo', stage: StageId.Infrastructure })}
                />
              ))}
            </div>
          </div>
        )
      })}
      <p className="hint" role="status">
        {counterText(on, choices.length)}
      </p>
      {anyQuestions && <p className="hint">{QUESTIONS_LEGEND}</p>}
      {confirming && (
        <ConfirmDialog
          title={`Turn off ${confirming.title}?`}
          cancelLabel={KEEP_ON}
          confirmLabel={TURN_OFF}
          onCancel={() => setConfirming(undefined)}
          onConfirm={() => {
            setConfirming(undefined)
            send({ feature: confirming.id, enabled: false })
          }}
        >
          <p>{confirming.consequence || confirming.summary}</p>
          <p className="hint">
            <a href={repositoryDocUrl(role.docs)} target="_blank" rel="noreferrer">
              What the {role.title} role needs ↗
            </a>
          </p>
        </ConfirmDialog>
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
