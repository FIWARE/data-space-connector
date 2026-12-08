/** GET /api/infrastructure: Stage 4's dependencies, their modes and the questions each mode asks (ADR 0036). */
import { api } from './client'
import type { Condition, FoundationOption, FoundationType, TargetRef } from './foundations'

/** The three ways a dependency is provided, `model.ModeBundled`/`ModeCluster`/`ModeExternal` in Go. */
export const ModeId = { Bundled: 'bundled', Cluster: 'cluster', External: 'external' } as const
export type ModeId = (typeof ModeId)[keyof typeof ModeId]

/** The ingress a per-ingress question was expanded for; its row renders only while `owner` (a foundation id) resolves. */
export interface QuestionIngress {
  id: string
  label: string
  owner: string
}

/** The component row a perComponent question was expanded for; `features` hide the row while any is off. */
export interface QuestionComponent {
  id: string
  label: string
  note: string
  features: string[]
}

/** One entry of a question's defaults: a template in Stage 3's syntax or a constant, applied while `when` holds over
 *  the answers by infra id (`infra.postgres.layout`). */
export interface InfraDefault {
  value: string
  when: Condition | null
}

/** Asks a question only while another question of the same mode resolves to `equals`. */
export interface QuestionWhen {
  question: string
  equals: string
}

/** One data key a Secret must hold: a literal, or a `{{ .id }}` template whose live value is the answer `answer`. */
export interface RequirementKey {
  source: string
  /** The answer id the key reads; empty for a literal key. */
  answer: string
}

/** What the Secret a question names must hold; `purpose` is bundle data. */
export interface QuestionRequirement {
  keys: RequirementKey[]
  purpose: string
}

/** One question of a mode, mirroring the server's `questionBody`; `id` is local to the dependency. */
export interface InfraQuestion {
  id: string
  type: FoundationType
  label: string
  help: string
  doc: string
  /** The values a choice offers; empty for every other type. */
  options: FoundationOption[]
  /** Tried in order: the first whose `when` holds and whose references resolve derives the answer. */
  defaults: InfraDefault[]
  /** Hide the question while any is off; they include its dependency's and its row's. Display only. */
  features: string[]
  when: QuestionWhen | null
  readOnly: boolean
  /** Null for a plain question. */
  ingress: QuestionIngress | null
  /** Null unless the question is one row of a perComponent group. */
  component: QuestionComponent | null
  /** Null unless the answer names a Secret the deployment needs. */
  requirement: QuestionRequirement | null
}

/** One keyed element a mode writes, mirroring the server's `render.ElementRef`. */
export interface ElementRef {
  list: string
  element: string
}

/** One mode of a dependency; `keys` are the chart keys it may write. Every string is bundle data. */
export interface Mode {
  id: ModeId
  label: string
  note: string
  warning: string
  doc: string
  development: boolean
  productionDoc: string
  keys: TargetRef[]
  /** The keyed list elements among `keys`, named as a render's `Withheld` names them. */
  elements: ElementRef[]
  questions: InfraQuestion[]
  /** Features the mode forces off and stops offering, already closed over `requires` (ADR 0040). */
  excludes: string[]
  /** Stage 3 foundations the mode drops. */
  omits: string[]
}

/** One Stage 4 dependency in bundle order, mirroring the server's `dependencyBody`. */
export interface Dependency {
  id: string
  title: string
  help: string
  doc: string
  clusterWide: boolean
  /** Hide the dependency on Stage 4 while any is off; display only. */
  features: string[]
  /** The questions a cluster scan fills; resetting a detected choice removes their answers (ADR 0038). */
  detectAnswers: string[]
  /** What else leaves with the operator when a `bundled` is switched to `cluster`, as a clause; empty for nothing. */
  switchNote: string
  modes: Mode[]
}

/** Answer of GET /api/infrastructure. */
export interface InfrastructureList {
  dependencies: Dependency[]
}

/** GET /api/infrastructure; an empty `version` means the chart's latest. 404 for a chart or version without a bundle. */
export function fetchInfrastructure(chart: string, version: string, signal?: AbortSignal): Promise<InfrastructureList> {
  return api<InfrastructureList>(`/infrastructure?${new URLSearchParams({ chart, version })}`, { signal })
}
