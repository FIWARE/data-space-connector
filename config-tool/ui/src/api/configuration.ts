/** GET and POST /api/configuration: Stage 6's question definitions and the pages of a profile (ADR 0044). */
import { api } from './client'
import type { FoundationOption, TargetRef } from './foundations'
import type { Profile } from './profile'
import type { AnswerLabel, KnownAnswerLabel } from './render'

/** A question's declared type, mirroring `model.QuestionType`. */
export type QuestionType =
  | 'string'
  | 'url'
  | 'bool'
  | 'number'
  | 'integer'
  | 'enum'
  | 'stringList'
  | 'secretRef'
  | 'serviceTable'
  | 'did'
  | 'podSelectors'

/** One `podSelectors` row: the pods with all `podLabels` in `namespace`, as `model.PodSelectorNamespace`/`Labels` name them. */
export interface PodSelector {
  namespace: string
  podLabels: Record<string, string>
}

/** One credential a scope requires, in stored answer form; unset fields take their defaults (ADR 0046). */
export interface ServiceCredential {
  type: string
  format?: string
  query?: string
  issuers?: string
}

/** One verifier scope of a service row. */
export interface ServiceScope {
  name: string
  credentials: ServiceCredential[]
}

/** One row of the services table in stored answer form; a removed seed holds only `id` and `removed`. */
export interface ServiceRowAnswer {
  id: string
  feature?: string
  /** The in-cluster address; `port` is unset while a draft lacks it. */
  address?: { host: string; port?: number; path?: string }
  /** The public path, `/*` when unset. */
  path?: string
  /** The id of the allowed `host.*` foundation the row is served on. */
  publicHost?: string
  scopes?: ServiceScope[]
  removed?: boolean
}

/** An allowed public host; `seed` is the id of the seed that reserves it, '' when none does. */
export interface ServiceHost extends AnswerLabel {
  seed: string
}

/** What a serviceTable field offers, mirroring the server's `servicesBody`. */
export interface ServicesOffer {
  /** The feature an own row needs on. */
  ownFeature: string
  /** The answer whose types are the only credential types offered. */
  credentialTypes: AnswerLabel
  hosts: ServiceHost[]
  seeds: { feature: string; row: ServiceRowAnswer }[]
  formats: string[]
  issuers: string[]
}

/** One Stage 6 field, mirroring the server's `featureQuestionBody`; `default` is the chart default, never an answer. */
export interface Question {
  answerId: string
  id: string
  label: string
  help: string
  type: QuestionType
  options: FoundationOption[]
  default: unknown
  /** The smallest number or integer accepted; null without a bound. */
  minimum: number | null
  required: boolean
  docs: string
  renders: TargetRef[]
  /** The foundation the field follows until overridden (ADR 0045); null for none. */
  inheritsFrom: KnownAnswerLabel | null
  /** Set on a serviceTable question only. */
  services?: ServicesOffer
}

/** One feature's page definition in catalogue order; `questions` is empty while it has nothing to configure yet. */
export interface FeatureQuestions {
  feature: string
  title: string
  summary: string
  docs: string
  /** The chart keys the feature owns, which the page names. */
  keys: string[]
  questions: Question[]
}

/** Answer of GET /api/configuration. */
export interface QuestionList {
  features: FeatureQuestions[]
}

/** How far a page is configured, mirroring `configuration.Status`. */
export const PageStatus = { Defaults: 'defaults', Incomplete: 'incomplete', Configured: 'configured' } as const
export type PageStatus = (typeof PageStatus)[keyof typeof PageStatus]

/** One Stage 6 page, mirroring `configuration.Page`; every list holds answer ids in declared order. */
export interface Page {
  feature: string
  questions: string[]
  answered: string[]
  /** Rendered from the loaded file's pinned value; they count as answered. */
  kept: string[]
  /** Listed by a loaded marker but not read back; dropped unless answered. */
  underived: string[]
  /** Unanswered inherited questions whose source resolves; they satisfy Required but do not configure the page. */
  inherited: string[]
  /** Answered inherited questions, a subset of `answered`. */
  overridden: string[]
  missing: string[]
  status: PageStatus
  /** The effective rows of the page's services table as the render handled them; unset without a table. */
  services?: ServiceRowState[]
}

/** What the render did with one effective row, mirroring `configuration.ServiceRow`. */
export interface ServiceRowState {
  id: string
  feature: string
  kind: 'seeded' | 'edited' | 'own'
  status: 'rendered' | 'kept' | 'gatedOff' | 'incomplete' | 'unready'
  /** The features whose being off gates the row. */
  off?: string[]
}

/** Answer of POST /api/configuration; `pages` are in dependency order. */
export interface PagesResult {
  pages: Page[]
  needConfiguration: number
  /** Each allowed public host of the services table resolved over the answers; '' while unresolved. */
  serviceHosts?: Record<string, string>
}

/** GET /api/configuration for chart@version; an empty version means the latest. 404 arrives as ApiError. */
export function fetchQuestions(chart: string, version: string, signal?: AbortSignal): Promise<QuestionList> {
  const query = new URLSearchParams({ chart, version })
  return api<QuestionList>(`/configuration?${query.toString()}`, { signal })
}

/** POST /api/configuration; no side effects. 422 (invalid profile, stale load) arrives as ApiError. */
export function fetchPages(profile: Profile, sourceSha256?: string, signal?: AbortSignal): Promise<PagesResult> {
  return api<PagesResult>('/configuration', { method: 'POST', body: JSON.stringify({ profile, sourceSha256 }), signal })
}
