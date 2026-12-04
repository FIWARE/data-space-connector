/** Stage 4's state over `profile.infrastructure`: the active mode, which questions it asks and their resolved values. */
import type { Condition, Foundation } from '../api/foundations'
import type { Dependency, InfraQuestion, Mode } from '../api/infrastructure'
import type { Answers, AnswerValue, InfraChoice } from './answers'
import { checkAnswer, featureOff, fill, resolvedAnswer, textAnswer, validAnswers, type FeatureAnswers, type ReservedRefs } from './foundations'
import { infraModeFieldId, infraQuestionFieldId, type InfraFieldId } from './openQuestions'

/** The prefix of an infrastructure answer's id in templates and conditions, `model.InfraIDPrefix` in Go. */
export const INFRA_ID_PREFIX = 'infra.'

/** What an infrastructure default may refer to: the Stage 3 answers the render is sent, the reserved refs and the
 *  resolved infrastructure answers by infra id; `features` decide what Stage 4 hides. */
export interface InfraContext {
  values: Record<string, AnswerValue>
  foundations: readonly Foundation[]
  reserved: ReservedRefs
  infra: Readonly<Record<string, string>>
  features: FeatureAnswers & Pick<Answers, 'infrastructure'>
  /** The features the chosen modes exclude (`excludedFeatures`). */
  excluded: ReadonlySet<string>
}

/** The context the defaults resolve in; only well-formed answers count, as only those are rendered. A `preset`
 *  (`featureAnswers`) decides the features the profile has not recorded. */
export function infraContext(
  answers: Answers & Pick<FeatureAnswers, 'preset'>,
  foundations: readonly Foundation[] = [],
  reserved: ReservedRefs,
  dependencies: readonly Dependency[] = [],
): InfraContext {
  const base = {
    values: validAnswers(answers.values, foundations, reserved),
    foundations,
    reserved,
    infra: {},
    features: answers,
    excluded: excludedFeatures(dependencies, answers.infrastructure),
  }
  return { ...base, infra: resolveInfra(answers.infrastructure, dependencies, base) }
}

/** The infra id of question `question` of `dependency`, `model.InfraQuestionID` in Go. */
export function infraId(dependency: string, question: string): string {
  return `${INFRA_ID_PREFIX}${dependency}.${question}`
}

const INFRA_REFERENCE = /\{\{\s*\.(infra\.[\w.]+)\s*\}\}/g

// Every question's answer by infra id: the well-formed given one, else its first default that applies; a default may
// refer to other questions, which resolve first.
function resolveInfra(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[], base: InfraContext): Record<string, string> {
  const questions = new Map<string, InfraQuestion>()
  const given = new Map<string, string>()
  for (const dep of dependencies) {
    const { answers } = choiceOf(infrastructure, dep.id)
    for (const q of dep.modes.flatMap((m) => m.questions)) {
      const id = infraId(dep.id, q.id)
      questions.set(id, q)
      const value = textAnswer(answers[q.id])
      if (!q.readOnly && value !== undefined && checkAnswer(q.type, value, q.options) === undefined) given.set(id, value)
    }
  }
  const resolved: Record<string, string> = {}
  const visiting = new Set<string>()
  const ref = (id: string): string | undefined => (id.startsWith(INFRA_ID_PREFIX) ? resolve(id) : stage3Ref(id, base))
  const resolve = (id: string): string | undefined => {
    const q = questions.get(id)
    if (id in resolved || !q || visiting.has(id)) return resolved[id]
    visiting.add(id)
    const value = given.get(id) ?? defaultOf(q, base, ref)
    visiting.delete(id)
    if (value !== undefined) resolved[id] = value
    return value
  }
  questions.forEach((_, id) => resolve(id))
  return resolved
}

function stage3Ref(id: string, ctx: InfraContext): string | undefined {
  return ctx.reserved[id] ?? resolvedAnswer(id, ctx.values, ctx.foundations, ctx.reserved)
}

function conditionHolds(when: Condition, ref: (id: string) => string | undefined): boolean {
  const value = ref(when.id)
  return when.set ? value !== undefined : value === when.equals
}

// The first default of q whose when holds and whose references resolve, filled; ref resolves an id of either stage.
function defaultOf(q: InfraQuestion, ctx: InfraContext, ref: (id: string) => string | undefined): string | undefined {
  for (const d of q.defaults) {
    if (d.when && !conditionHolds(d.when, ref)) continue
    const infra: Record<string, string> = {}
    for (const [, id = ''] of d.value.matchAll(INFRA_REFERENCE)) {
      const value = ref(id)
      if (value !== undefined) infra[id] = value
    }
    const value = fill(d.value, ctx.values, ctx.foundations, { ...ctx.reserved, ...infra })
    if (value !== undefined) return value
  }
  return undefined
}

/** Whether a feature `item` is gated on is off or excluded, which hides it on Stage 4, as the render skips it. */
export function infraHidden(item: { features: readonly string[] }, ctx: InfraContext): boolean {
  return featureOff({ features: [...item.features] }, ctx.features, ctx.excluded)
}

/** The features the chosen modes exclude, `model.Bundle.Excluded` in Go; the server already closed them over `requires`. */
export function excludedFeatures(dependencies: readonly Dependency[], infrastructure: Record<string, InfraChoice>): Set<string> {
  return new Set(chosenModes(dependencies, infrastructure).flatMap((m) => m.excludes))
}

/** The Stage 3 foundations the chosen modes omit, `model.Bundle.Omitted` in Go. */
export function omittedFoundations(dependencies: readonly Dependency[], infrastructure: Record<string, InfraChoice>): Set<string> {
  return new Set(chosenModes(dependencies, infrastructure).flatMap((m) => m.omits))
}

function chosenModes(dependencies: readonly Dependency[], infrastructure: Record<string, InfraChoice>): Mode[] {
  return dependencies.flatMap((d) => activeMode(d, choiceOf(infrastructure, d.id)) ?? [])
}

/** Whether Stage 4 hides `dep`, `model.Bundle.DependencyGated` in Go: a feature of it is off or excluded by another
 *  dependency. What its own chosen mode excludes does not count, so the user can switch that mode back. */
export function dependencyHidden(
  dep: Dependency,
  dependencies: readonly Dependency[],
  answers: FeatureAnswers & Pick<Answers, 'infrastructure'>,
): boolean {
  const own = activeMode(dep, choiceOf(answers.infrastructure, dep.id))?.excludes ?? []
  const excluded = excludedFeatures(dependencies, answers.infrastructure)
  return dep.features.some((f) => !own.includes(f) && featureOff({ features: [f] }, answers, excluded))
}

const NO_CHOICE: InfraChoice = { mode: '', answers: {} }

/** The stored choice of `dependency`; a never-touched dependency has no mode and no answers. */
export function choiceOf(infrastructure: Record<string, InfraChoice>, dependency: string): InfraChoice {
  return infrastructure[dependency] ?? NO_CHOICE
}

/** The chosen mode, or undefined while none (or one the dependency does not offer) is chosen. */
export function activeMode(dep: Dependency, choice: InfraChoice): Mode | undefined {
  return dep.modes.find((m) => m.id === choice.mode)
}

/** The question `id` of any mode of `dep`; question ids are unique across a dependency's modes. */
export function questionOf(dep: Dependency, id: string): InfraQuestion | undefined {
  return dep.modes.flatMap((m) => m.questions).find((q) => q.id === id)
}

/** The value the question's defaults derive; undefined without one that applies or while its references are unresolved. */
export function derivedValue(q: InfraQuestion, ctx: InfraContext): string | undefined {
  return defaultOf(q, ctx, (id) => (id.startsWith(INFRA_ID_PREFIX) ? ctx.infra[id] : stage3Ref(id, ctx)))
}

/** The given answer, else the derived one; a read-only question never takes a given answer. */
export function questionValue(q: InfraQuestion, choice: InfraChoice, ctx: InfraContext): string | undefined {
  const given = q.readOnly ? undefined : textAnswer(choice.answers[q.id])
  return given ?? derivedValue(q, ctx)
}

/** The questions `mode` asks right now: those whose features are on and whose `when` holds over the resolved answers
 *  of the same mode, and per-ingress ones only while their ingress's owner resolves, as only then does the answer render. */
export function shownQuestions(mode: Mode, choice: InfraChoice, ctx: InfraContext): InfraQuestion[] {
  return mode.questions.filter((q) => !infraHidden(q, ctx) && whenHolds(mode, q, choice, ctx) && ownerResolves(q, ctx))
}

/** The per-ingress questions of `mode` held back because their ingress's owner (a Stage 3 host) is unresolved. */
export function pendingIngressQuestions(mode: Mode, choice: InfraChoice, ctx: InfraContext): InfraQuestion[] {
  return mode.questions.filter((q) => !infraHidden(q, ctx) && whenHolds(mode, q, choice, ctx) && !ownerResolves(q, ctx))
}

/** The dependencies Stage 4 shows (`dependencyHidden`). */
export function shownDependencies(dependencies: readonly Dependency[], ctx: InfraContext): Dependency[] {
  return dependencies.filter((d) => !dependencyHidden(d, dependencies, ctx.features))
}

function whenHolds(mode: Mode, q: InfraQuestion, choice: InfraChoice, ctx: InfraContext): boolean {
  if (!q.when) return true
  const other = mode.questions.find((o) => o.id === q.when?.question)
  return other !== undefined && questionValue(other, choice, ctx) === q.when.equals
}

function ownerResolves(q: InfraQuestion, ctx: InfraContext): boolean {
  return !q.ingress || resolvedAnswer(q.ingress.owner, ctx.values, ctx.foundations, ctx.reserved) !== undefined
}

/** The format error of every given answer of a known question, by field id, inactive modes included. */
export function infraErrors(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[] = []): Record<InfraFieldId, string> {
  const errors: Record<InfraFieldId, string> = {}
  for (const dep of dependencies) {
    for (const [id, value] of Object.entries(choiceOf(infrastructure, dep.id).answers)) {
      const q = questionOf(dep, id)
      const error = q && checkAnswer(q.type, value, q.options)
      if (error) errors[infraQuestionFieldId(dep.id, id)] = error
    }
  }
  return errors
}

/** The format errors of the active mode's shown questions; an inactive or hidden answer is not rendered. */
export function shownInfraErrors(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[] = [], ctx: InfraContext): Record<InfraFieldId, string> {
  const errors = infraErrors(infrastructure, dependencies)
  const shown = new Set(shownFields(infrastructure, dependencies, ctx))
  return Object.fromEntries(Object.entries(errors).filter(([field]) => shown.has(field as InfraFieldId)))
}

/** `infrastructure` without the answers that have a format error, so one bad field does not make every profile
 *  request a 422; unchanged while the dependencies are not loaded. */
export function validInfrastructure(infrastructure: Record<string, InfraChoice>, dependencies?: readonly Dependency[]): Record<string, InfraChoice> {
  if (!dependencies) return infrastructure
  const errors = infraErrors(infrastructure, dependencies)
  return Object.fromEntries(
    Object.entries(infrastructure).map(([dep, choice]) => [
      dep,
      { ...choice, answers: Object.fromEntries(Object.entries(choice.answers).filter(([q]) => !(infraQuestionFieldId(dep, q) in errors))) },
    ]),
  )
}

/** Every Stage 4 field asked right now, in screen order: each shown dependency's mode, then its active mode's shown questions. */
export function shownFields(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[], ctx: InfraContext): InfraFieldId[] {
  return shownDependencies(dependencies, ctx).flatMap((dep) => {
    const choice = choiceOf(infrastructure, dep.id)
    const mode = activeMode(dep, choice)
    const questions = mode ? shownQuestions(mode, choice, ctx) : []
    return [infraModeFieldId(dep.id), ...questions.map((q) => infraQuestionFieldId(dep.id, q.id))]
  })
}

/** The Stage 4 fields that are unanswered: an unchosen mode, a shown question with neither a given nor a derived answer.
 *  A read-only question cannot be answered here, so only its marker counts it; its unresolved ref is counted where asked. */
export function unansweredInfra(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[], ctx: InfraContext): InfraFieldId[] {
  return shownDependencies(dependencies, ctx).flatMap((dep) => {
    const choice = choiceOf(infrastructure, dep.id)
    const mode = activeMode(dep, choice)
    if (!mode) return [infraModeFieldId(dep.id)]
    return shownQuestions(mode, choice, ctx)
      .filter((q) => !q.readOnly && questionValue(q, choice, ctx) === undefined)
      .map((q) => infraQuestionFieldId(dep.id, q.id))
  })
}

/** `infrastructure` with `dependency`'s mode set as the user's; the answers of every mode are kept for a switch back. */
export function setInfraMode(infrastructure: Record<string, InfraChoice>, dependency: string, mode: string): Record<string, InfraChoice> {
  return { ...infrastructure, [dependency]: { mode, answers: choiceOf(infrastructure, dependency).answers } }
}

/** `infrastructure` with a question answered, making the choice the user's; an empty value is no answer, so the
 *  question's default applies again. */
export function setInfraAnswer(
  infrastructure: Record<string, InfraChoice>,
  dependency: string,
  question: string,
  value: AnswerValue,
): Record<string, InfraChoice> {
  const choice = choiceOf(infrastructure, dependency)
  const answers = Object.fromEntries(Object.entries(choice.answers).filter(([id]) => id !== question))
  if (value !== '') answers[question] = value
  return { ...infrastructure, [dependency]: { mode: choice.mode, answers } }
}

/** `infrastructure` without the dependencies, modes and questions `dependencies` does not declare; unchanged when
 *  nothing goes. */
export function declaredInfrastructure(infrastructure: Record<string, InfraChoice>, dependencies: readonly Dependency[]): Record<string, InfraChoice> {
  let pruned = false
  const kept: Record<string, InfraChoice> = {}
  for (const [id, choice] of Object.entries(infrastructure)) {
    const dep = dependencies.find((d) => d.id === id)
    if (!dep) {
      pruned = true
      continue
    }
    const answers = Object.fromEntries(Object.entries(choice.answers).filter(([q]) => questionOf(dep, q) !== undefined))
    const mode = activeMode(dep, choice) ? choice.mode : ''
    pruned ||= mode !== choice.mode || Object.keys(answers).length !== Object.keys(choice.answers).length
    // A detected source needs its mode, so it goes with a pruned one.
    kept[id] = mode !== '' && choice.source ? { mode, source: choice.source, answers } : { mode, answers }
  }
  return pruned ? kept : infrastructure
}

/** The value an inherited question follows (ADR 0035): its source, a Stage 3 or `infra.*` foundation, as resolved in ctx. */
export function sourceValue(id: string, ctx: InfraContext): string | undefined {
  return id.startsWith(INFRA_ID_PREFIX) ? ctx.infra[id] : resolvedAnswer(id, ctx.values, ctx.foundations, ctx.reserved)
}
