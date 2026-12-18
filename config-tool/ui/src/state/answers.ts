/** The answer set: what the user decided, mirroring the Go `profile` package. */
import type { PodSelector, ServiceRowAnswer } from '../api/configuration'
import type { CredentialType } from '../api/foundations'
import type { ScanState } from './scan'

/** Where the generated values go. */
export const TargetType = { File: 'file', Cluster: 'cluster' } as const
export type TargetType = (typeof TargetType)[keyof typeof TargetType]

/** Development or production defaults. */
export const Environment = { Development: 'development', Production: 'production' } as const
export type Environment = (typeof Environment)[keyof typeof Environment]

/** The chart a new configuration starts from. */
export const DEFAULT_CHART = 'data-space-connector'

/** A radio nobody has picked yet: an open question, never a hidden default. */
export const UNANSWERED = ''
export type Unanswered = typeof UNANSWERED

/** Where and how the connector is deployed; only the kube context name is ever kept, never the kubeconfig path. */
export interface Target {
  type: TargetType | Unanswered
  context?: string
  namespace: string
  createNamespace: boolean
  releaseName: string
  chart: string
  chartVersion: string
  environment: Environment | Unanswered
  /** The user's answer that another connector or Trust Anchor already runs in the cluster; a scan never sets it. */
  sharedCluster?: boolean
}

/** Who decided a feature's state; `dependency` is set by resolving another toggle (ADR 0025 §7, ADR 0043). */
export type FeatureSource = 'preset' | 'loaded' | 'user' | 'dependency'

/** The recorded state of one catalogue feature, mirroring `profile.FeatureState`. */
export interface FeatureState {
  enabled: boolean
  source: FeatureSource
}

/** Everything answered so far; later stages add their sections. `features` is empty while no role is picked. */
export interface Answers {
  target: Target
  role?: string
  features: Record<string, FeatureState>
  /** Foundation answers by dotted id (`domain.base`); an absent id is unanswered and renders nothing. */
  values: Record<string, AnswerValue>
  /** Stage 4 choices by dependency id; answers of an inactive mode are kept for a switch back. */
  infrastructure: Record<string, InfraChoice>
}

/** One dependency's mode and its answers by local question id, mirroring `profile.InfraChoice`; `mode` is
 *  UNANSWERED while none is chosen. */
export interface InfraChoice {
  mode: string
  /** Set only while the tool decided the mode (a scan, or a refused `bundled`); any user edit drops it. Never set
   *  without a mode. */
  source?: InfraSource
  answers: Record<string, AnswerValue>
}

/** `profile.SourceDetected`: a mode a cluster scan pre-selected (ADR 0038). */
export const INFRA_SOURCE_DETECTED = 'detected'
/** `profile.SourceRefused`: mode cluster selected because `bundled` was refused for a cluster-wide dependency (ADR 0041). */
export const INFRA_SOURCE_REFUSED = 'refused'
export type InfraSource = typeof INFRA_SOURCE_DETECTED | typeof INFRA_SOURCE_REFUSED

/** An answer's value: a string, a `bool` answer, a `credentialTypes` list, or a Stage 6 `number`/`stringList`/`serviceTable`/`podSelectors` answer. */
export type AnswerValue = string | boolean | number | CredentialType[] | string[] | ServiceRowAnswer[] | PodSelector[]

/** A fresh answer set, as "New configuration" starts it. */
export function emptyAnswers(): Answers {
  return {
    target: {
      type: UNANSWERED,
      namespace: '',
      createNamespace: false,
      releaseName: '',
      chart: DEFAULT_CHART,
      chartVersion: '',
      environment: UNANSWERED,
    },
    features: {},
    values: {},
    infrastructure: {},
  }
}

/** State of the running tool that never goes into the answer set; `kubeconfig` is undefined until pre-filled or typed. */
export interface Session {
  kubeconfig?: string
  /** The context the user last picked, restored when a later read has it; CLEARED_CONTEXT blocks the preselection. */
  chosenContext?: string
  /** The last cluster scan; cleared whenever its key (context, release, chart, ...) changes. */
  scan?: ScanState
  /** Stage 1's names-free lookup of the releases in the cluster; cleared only when the cluster (kubeconfig, context,
   *  target type) changes, so typing names keeps it. */
  lookup?: ScanState
}

/** `Session.chosenContext` once the user picked the empty option; undefined means never picked. */
export const CLEARED_CONTEXT = ''
