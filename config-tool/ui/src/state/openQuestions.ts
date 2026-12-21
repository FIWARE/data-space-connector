/** Open questions: fields left unanswered or deliberately marked "ask later", each counted once. */
import type { FeatureQuestions, Page } from '../api/configuration'
import type { Foundation } from '../api/foundations'
import type { Feature } from '../api/roles'
import type { Dependency } from '../api/infrastructure'
import { TargetType, type Target } from './answers'
import { currentPage, questionErrors, questionFeature } from './configuration'
import { answerErrors, featureAnswers, reservedRefs, TARGET_ENVIRONMENT_REF, TARGET_NAMESPACE_REF, TARGET_RELEASE_REF } from './foundations'
import { INFRA_ID_PREFIX, infraContext, shownFields, shownInfraErrors, unansweredInfra } from './infrastructure'
import type { Issues } from './issues'
import type { AppState } from './reducer'
import { StageId } from './stageIds'
import { MSG_REQUIRED, TargetField, validateTarget } from './target'

/** A Target field's id. */
export type TargetFieldId = `target.${TargetField}`

/** The open-question id of a foundation answer, `answers.<dotted id>` as the server names it. */
export type AnswerFieldId = `answers.${string}`

/** The open-question id of a Stage 4 field: `infrastructure.<dependency>` is its mode, a further segment a question. */
export type InfraFieldId = `infrastructure.${string}`

/** A field an open question can name, `<section>.<key>` as in the profile's `open`. */
export type FieldId = TargetFieldId | AnswerFieldId | InfraFieldId

/** A Stage 5 feature toggle, `model.FeatureFieldPrefix` + its id: a finding may name it, but it is never marked open. */
export type FeatureFieldId = `features.${string}`

/** Anything a link can focus: a question or a feature toggle. */
export type FocusId = QuestionId | FeatureFieldId

type Section = FieldId extends `${infer S}.${string}` ? S : never

// Every foundation the shipped bundles declare is asked on Foundations (`stage: foundations`); a feature question's
// answer on Configuration, which `fieldStage` tells from the question definitions.
const SECTION_STAGES: Record<Section, StageId> = { target: StageId.Target, answers: StageId.Foundations, infrastructure: StageId.Infrastructure }

const ANSWERS_PREFIX = 'answers.'
/** `model.InfrastructureFieldPrefix` in Go. */
const INFRA_PREFIX = 'infrastructure.'
/** `model.FeatureFieldPrefix` in Go. */
const FEATURE_PREFIX = 'features.'
/** `overrides.FieldPrefix` in Go: the rest of the field is a key the Expert editor shows. */
const OVERRIDES_PREFIX = 'overrides.'

/** The field id of a Target field. */
export function targetFieldId(field: TargetField): TargetFieldId {
  return `target.${field}`
}

/** The field id of a foundation answer. */
export function answerFieldId(id: string): AnswerFieldId {
  return `${ANSWERS_PREFIX}${id}`
}

/** Whether `field` names a foundation answer. */
export function isAnswerFieldId(field: string): field is AnswerFieldId {
  return field.startsWith(ANSWERS_PREFIX)
}

/** The answer id an answer's field id names. */
export function answerId(field: AnswerFieldId): string {
  return field.slice(ANSWERS_PREFIX.length)
}

/** `model.ModeQuestion`: the local id of a dependency's mode among its infra ids. */
const MODE_QUESTION = 'mode'

// The Stage 1 field each reserved ref reads.
const RESERVED_REF_FIELDS: Readonly<Record<string, TargetField>> = {
  [TARGET_ENVIRONMENT_REF]: TargetField.Environment,
  [TARGET_RELEASE_REF]: TargetField.ReleaseName,
  [TARGET_NAMESPACE_REF]: TargetField.Namespace,
}

/** The field a pin's source is asked in: a reserved ref's Stage 1 field, an `infra.*` id's Stage 4 field, else the answer's. */
export function sourceFieldId(id: string): FieldId {
  const target = RESERVED_REF_FIELDS[id]
  if (target) return targetFieldId(target)
  if (id.startsWith(INFRA_ID_PREFIX)) {
    const rest = id.slice(INFRA_ID_PREFIX.length)
    const dot = rest.indexOf('.')
    const dependency = rest.slice(0, dot)
    const question = rest.slice(dot + 1)
    return question === MODE_QUESTION ? infraModeFieldId(dependency) : infraQuestionFieldId(dependency, question)
  }
  return answerFieldId(id)
}

/** The field id of a dependency's mode. */
export function infraModeFieldId(dependency: string): InfraFieldId {
  return `${INFRA_PREFIX}${dependency}`
}

/** The field id of a dependency's question; `question` is its local id, `secret.keycloak` for a per-ingress one. */
export function infraQuestionFieldId(dependency: string, question: string): InfraFieldId {
  return `${INFRA_PREFIX}${dependency}.${question}`
}

/** Whether `field` names a Stage 4 mode or question. */
export function isInfraFieldId(field: string): field is InfraFieldId {
  return field.startsWith(INFRA_PREFIX)
}

/** The dependency and local question id an infrastructure field names; `question` is undefined for the mode. */
export function infraField(field: InfraFieldId): { dependency: string; question?: string } {
  const rest = field.slice(INFRA_PREFIX.length)
  const dot = rest.indexOf('.')
  return dot < 0 ? { dependency: rest } : { dependency: rest.slice(0, dot), question: rest.slice(dot + 1) }
}

/** Whether `id` is a field id the UI knows: a Target field, any foundation answer or any infrastructure field (the
 *  server checks the id). */
export function isFieldId(id: string): id is FieldId {
  for (const prefix of [ANSWERS_PREFIX, INFRA_PREFIX]) {
    if (id.startsWith(prefix)) return id.length > prefix.length
  }
  return (FIELD_IDS as readonly string[]).includes(id)
}

/** The field id of a feature's Stage 5 toggle. */
export function featureFieldId(feature: string): FeatureFieldId {
  return `${FEATURE_PREFIX}${feature}`
}

/** Whether `id` names a feature toggle. */
export function isFeatureFieldId(id: string): id is FeatureFieldId {
  return id.startsWith(FEATURE_PREFIX) && id.length > FEATURE_PREFIX.length
}

/** Whether `id` is a field a link can focus on its stage: a field id or a feature toggle. */
export function isFocusId(id: string): id is FieldId | FeatureFieldId {
  return isFieldId(id) || isFeatureFieldId(id)
}

/** Whether `id` names a key of the overrides layer, which only the Expert editor shows. */
export function isOverridesField(id: string): boolean {
  return id.startsWith(OVERRIDES_PREFIX) && id.length > OVERRIDES_PREFIX.length
}

/** The values path an overrides field names; undefined for any other field. */
export function overridesPath(id: string): string | undefined {
  return isOverridesField(id) ? id.slice(OVERRIDES_PREFIX.length) : undefined
}

/** Every Target field id, in screen order. */
export const FIELD_IDS: readonly TargetFieldId[] = Object.values(TargetField).map(targetFieldId)

/** How Review names each Target field. */
export const FIELD_LABELS: Record<TargetFieldId, string> = {
  'target.type': 'Target',
  'target.context': 'Kube context',
  'target.namespace': 'Namespace',
  'target.createNamespace': 'Create the namespace',
  'target.releaseName': 'Release name',
  'target.chart': 'Chart',
  'target.chartVersion': 'Chart version',
  'target.environment': 'Environment',
}

/** The Role stage's question; it has no "ask later" marker, so it is not a `FieldId`. */
export const ROLE_QUESTION = 'role'

/** Anything Review can list as open: a markable field or the role. */
export type QuestionId = FieldId | typeof ROLE_QUESTION

/** The stage that asks the question; an answer is a foundation's unless `questions` declares it. */
export function fieldStage(id: FocusId, questions?: readonly FeatureQuestions[]): StageId {
  if (id === ROLE_QUESTION) return StageId.Role
  if (isFeatureFieldId(id)) return StageId.Features
  if (isAnswerFieldId(id) && questionFeature(questions, answerId(id))) return StageId.Configuration
  return SECTION_STAGES[id.split('.')[0] as Section]
}

/** How Review names a field; an answer takes its foundation's label or its feature's title and question's label, an
 *  infrastructure field its dependency's title and question's label, a toggle its feature's catalogue title, each its id
 *  until the labels are loaded. */
export function fieldLabel(
  id: FieldId | FeatureFieldId,
  foundations: readonly Foundation[] = [],
  dependencies: readonly Dependency[] = [],
  questions: readonly FeatureQuestions[] = [],
  features: readonly Pick<Feature, 'id' | 'title'>[] = [],
): string {
  if (isFeatureFieldId(id)) {
    const feature = id.slice(FEATURE_PREFIX.length)
    return features.find((f) => f.id === feature)?.title ?? questions.find((f) => f.feature === feature)?.title ?? feature
  }
  if (isInfraFieldId(id)) return infraFieldLabel(id, dependencies)
  if (!id.startsWith(ANSWERS_PREFIX)) return FIELD_LABELS[id as TargetFieldId]
  const answer = id.slice(ANSWERS_PREFIX.length)
  const feature = questionFeature(questions, answer)
  const question = feature?.questions.find((q) => q.answerId === answer)
  if (feature && question) return `${feature.title}: ${question.label}`
  return foundations.find((f) => f.id === answer)?.label ?? answer
}

function infraFieldLabel(id: InfraFieldId, dependencies: readonly Dependency[]): string {
  const { dependency, question } = infraField(id)
  const dep = dependencies.find((d) => d.id === dependency)
  if (!dep) return id.slice(INFRA_PREFIX.length)
  if (question === undefined) return dep.title
  const q = dep.modes.flatMap((m) => m.questions).find((o) => o.id === question)
  if (!q) return `${dep.title}: ${question}`
  return `${dep.title}: ${q.label}${q.ingress ? ` (${q.ingress.label})` : ''}`
}

/** DOM id of the field's input, so a Review link can focus it. */
export function fieldElementId(id: FocusId): string {
  return `field-${id}`
}

const CLUSTER_ONLY: readonly TargetFieldId[] = [targetFieldId(TargetField.Context), targetFieldId(TargetField.CreateNamespace)]

// A file target hides the cluster fields, so their markers do not count; they are kept for a switch back.
function applies(id: TargetFieldId, target: Target): boolean {
  return target.type === TargetType.Cluster || !CLUSTER_ONLY.includes(id)
}

/** One open question as the rail counts it and Review lists it. */
export interface OpenQuestion {
  field: QuestionId
  stage: StageId
  label: string
  /** Deliberately marked "ask later", as opposed to merely unanswered. */
  marked: boolean
}

const ROLE_OPEN: OpenQuestion = { field: ROLE_QUESTION, stage: StageId.Role, label: 'Role', marked: false }

/** The union of unanswered and marked fields, an unpicked role, then marked answers: stage order, Stage 6 by page. An
 *  answer is open only when marked or a required Stage 6 question; unanswered, it renders nothing and the chart default
 *  stays. */
export function openQuestions(state: AppState): OpenQuestion[] {
  const target = state.answers.target
  const unanswered = new Set(
    validateTarget(target)
      .filter((e) => e.message === MSG_REQUIRED)
      .map((e) => targetFieldId(e.field)),
  )
  const targetFields = FIELD_IDS.filter((id) => unanswered.has(id) || (state.open.includes(id) && applies(id, target)))
  const question = (id: FieldId): OpenQuestion => ({
    field: id,
    stage: fieldStage(id, state.questions),
    label: fieldLabel(id, state.foundations, state.dependencies, state.questions),
    marked: state.open.includes(id),
  })
  const role = state.answers.role === undefined ? [ROLE_OPEN] : []
  const foundations = state.open.filter(isAnswerFieldId).filter((id) => fieldStage(id, state.questions) !== StageId.Configuration)
  return [
    ...targetFields.map(question),
    ...role,
    ...foundations.map(question),
    ...infraOpen(state).map(question),
    ...configurationOpen(state).map(question),
  ]
}

// Per page in page order, each question in declared order: an unanswered required one, or a marked one. An optional
// one renders nothing and leaves the chart default. A marked question of a feature without a page has no field to
// answer it in; its marker is kept for a switch back on. Until the pages are known, only the markers are.
function configurationOpen(state: AppState): AnswerFieldId[] {
  const marked = state.open.filter(isAnswerFieldId).filter((id) => fieldStage(id, state.questions) === StageId.Configuration)
  if (!state.pages) return marked
  return state.pages.flatMap((p) => {
    const missing = currentPage(p, state.questions, state.answers.values).missing
    return p.questions.map(answerFieldId).filter((id) => marked.includes(id) || missing.includes(answerId(id)))
  })
}

/** The open Stage 6 questions of one page, counted as `openQuestions` lists them; Stage 5's `⚙ n` marker shows it. */
export function pageOpenCount(state: AppState, page: Page): number {
  return configurationOpen(state).filter((id) => page.questions.includes(answerId(id))).length
}

// Only what Stage 4 asks right now counts: an inactive mode's or a hidden question's answer and marker are kept for a
// switch back. Until the dependencies are loaded, only the markers are known.
function infraOpen(state: AppState): InfraFieldId[] {
  const marked = state.open.filter(isInfraFieldId)
  if (!state.dependencies) return marked
  const { infrastructure, target } = state.answers
  const ctx = infraContext(featureAnswers(state), state.foundations, reservedRefs(target), state.dependencies)
  const unanswered = new Set(unansweredInfra(infrastructure, state.dependencies, ctx))
  return shownFields(infrastructure, state.dependencies, ctx).filter((id) => unanswered.has(id) || marked.includes(id))
}

/** The Target stage's footer and rail counters; a marked field with a format error counts as open and as an error. */
export function targetIssues(state: AppState): Issues {
  const errors = validateTarget(state.answers.target).filter((e) => e.message !== MSG_REQUIRED).length
  return { warnings: 0, errors, open: openCount(state, StageId.Target) }
}

/** The Role stage's counters: no role picked yet is one open question. */
export function roleIssues(state: AppState): Issues {
  return { warnings: 0, errors: 0, open: openCount(state, StageId.Role) }
}

/** The Foundations stage's counters: its marked answers and the answers with a format error. */
export function foundationIssues(state: AppState): Issues {
  const errors = Object.keys(answerErrors(state.answers.values, state.foundations, reservedRefs(state.answers.target))).length
  return { warnings: 0, errors, open: openCount(state, StageId.Foundations) }
}

/** The Infrastructure stage's counters: its open questions and the shown answers with a format error. */
export function infrastructureIssues(state: AppState): Issues {
  const { infrastructure, target } = state.answers
  const ctx = infraContext(featureAnswers(state), state.foundations, reservedRefs(target), state.dependencies)
  const errors = Object.keys(shownInfraErrors(infrastructure, state.dependencies, ctx)).length
  return { warnings: 0, errors, open: openCount(state, StageId.Infrastructure) }
}

/** The Configuration stage's counters: its open questions (unanswered required, marked) and the question answers with a
 *  format error on a shown page. */
export function configurationIssues(state: AppState): Issues {
  // Only fields on a page count: a leftover answer of a feature that is off has no field to fix it in.
  const shown = state.questions?.filter((f) => state.pages?.some((p) => p.feature === f.feature))
  const errors = Object.keys(questionErrors(state.answers.values, shown)).length
  return { warnings: 0, errors, open: openCount(state, StageId.Configuration) }
}

function openCount(state: AppState, stage: StageId): number {
  return openQuestions(state).filter((q) => q.stage === stage).length
}
