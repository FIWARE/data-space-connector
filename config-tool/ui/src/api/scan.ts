/** GET /api/cluster/scan: a read-only scan of a kube context and the Stage 4 modes it suggests (ADR 0038). */
import { api, type ProgressEvent } from './client'
import type { RefusalReason } from './ownership'

/** The probes of a scan, `model.Probe*` in Go. */
export const ProbeId = {
  CertManager: 'certManager',
  PostgresOperator: 'postgresOperator',
  MongoOperator: 'mongoOperator',
  IngressClasses: 'ingressClasses',
  StorageClasses: 'storageClasses',
  OTel: 'otel',
  Releases: 'releases',
} as const
export type ProbeId = (typeof ProbeId)[keyof typeof ProbeId]

/** The outcome of one probe, `cluster.Status`. Denied and failed never fail the scan. */
export const ProbeStatus = { Found: 'found', NotFound: 'notFound', Denied: 'denied', Failed: 'failed' } as const
export type ProbeStatus = (typeof ProbeStatus)[keyof typeof ProbeStatus]

/** Why a cluster call failed, `cluster.Category`; the server never sends client-go's own text. */
export type ScanReason = 'unreachable' | 'unauthorized' | 'forbidden' | 'timeout' | 'failed' | 'kubeconfig'

/** The Denied part naming a probe's controller Deployment list, Go's `deploymentsResource`. */
export const DEPLOYMENTS_RESOURCE = 'deployments.apps'
/** The releases probe's other denied parts, `cluster.SecretsResource` / `cluster.ConfigMapsResource`. */
export const SECRETS_RESOURCE = 'secrets'
export const CONFIGMAPS_RESOURCE = 'configmaps'

/** The kinds of `ScanFinding`, the `cluster.Kind*` constants. */
export const FindingKind = {
  Controller: 'controller',
  ClusterIssuer: 'clusterIssuer',
  Issuer: 'issuer',
  IngressClass: 'ingressClass',
  StorageClass: 'storageClass',
  Resource: 'resource',
  Release: 'release',
} as const

/** One object a probe saw, mirroring `cluster.Finding`; names, versions and booleans only. */
export interface ScanFinding {
  kind: string
  name: string
  namespace?: string
  /** The controller version, a resource's API version or a release's chart version. */
  version?: string
  default?: boolean
  /** A controller installed by the scanned target release. */
  ownRelease?: boolean
  /** The `meta.helm.sh/release-*` annotations of a controller; empty when unannotated. */
  releaseName?: string
  releaseNamespace?: string
  /** A release that renders the Zalando CR `postgres`. */
  postgresCluster?: boolean
  /** The IngressClass controller, the StorageClass provisioner or the release's chart. */
  detail?: string
  /** An issuer's readiness or a release's Helm status. */
  state?: string
  revision?: number
  /** How a release was found, sorted `helm` / `labels`. */
  sources?: string[]
}

/** One probe's outcome, mirroring `cluster.ProbeResult`; `denied` lists the parts a found probe could not read. */
export interface ProbeResult {
  id: string
  status: ProbeStatus
  reason?: ScanReason
  denied?: string[]
  items?: ScanFinding[]
}

/** What a suggestion asks of a dependency's choice, `detect.Action`. */
export const DetectAction = { Set: 'set', Clear: 'clear', Keep: 'keep' } as const
export type DetectAction = (typeof DetectAction)[keyof typeof DetectAction]

/** The scan's verdict on one dependency, mirroring `detect.Suggestion`. */
export interface Suggestion {
  action: DetectAction
  /** Set only with `set`. */
  mode?: string
  /** The detect answers exactly one found value fills. */
  answers?: Record<string, string>
  /** Every value found per detect answer, offered to the user. */
  options?: Record<string, string[]>
  probe: string
  /** Why `cluster` is pre-selected for a refused `bundled`; only `/api/ownership` fills it. */
  refused?: RefusalReason[]
}

/** Answer of GET /api/cluster/scan; an unreachable cluster or an unusable kubeconfig is a 200 with `reachable` false. */
export interface ScanResult {
  reachable: boolean
  reason?: ScanReason
  /** The fixed message of `reason`. */
  reasonText?: string
  context: string
  probes: ProbeResult[]
  /** By dependency id. */
  suggestions: Record<string, Suggestion>
}

/** The `cluster.Result` part of a scan, as POST bodies echo it: the server decodes it strictly, so the UI-only fields
 *  stay behind. */
export type ClusterResult = Pick<ScanResult, 'reachable' | 'reason' | 'probes'>

/** `scan` reduced to what a POST body may echo; undefined without a scan. */
export function clusterResult(scan: ScanResult | undefined): ClusterResult | undefined {
  return scan && { reachable: scan.reachable, reason: scan.reason, probes: scan.probes }
}

/** What a scan is taken for; `version` empty means the chart's latest. */
export interface ScanParams {
  kubeconfig: string
  context: string
  release: string
  namespace: string
  chart: string
  version: string
  /** The nonce the scan's progress events echo. */
  id: string
}

/** GET /api/cluster/scan. 400 for bad parameters, 404 for a chart or version without a bundle. */
export function fetchScan(params: ScanParams, signal?: AbortSignal): Promise<ScanResult> {
  return api<ScanResult>(`/cluster/scan?${new URLSearchParams({ ...params })}`, { signal })
}

/** The progress event types of a scan. */
export const SCAN_PROBE_EVENT = 'scanProbe'
export const SCAN_DONE_EVENT = 'scanDone'

/** One finished probe of the scan `id`, as its `scanProbe` event reports it. */
export interface ScanProgress {
  probe: string
  status: ProbeStatus
}

/** The probe a `scanProbe` event of scan `id` reports; undefined for any other event, another scan's included. */
export function scanProgressOf(event: ProgressEvent, id: string): ScanProgress | undefined {
  if (event.type !== SCAN_PROBE_EVENT || typeof event.payload !== 'object' || event.payload === null) return undefined
  const p = event.payload as { id?: unknown; probe?: unknown; status?: unknown }
  if (p.id !== id || typeof p.probe !== 'string' || typeof p.status !== 'string') return undefined
  return { probe: p.probe, status: p.status as ProbeStatus }
}

let scanCount = 0

/** A fresh scan nonce, unique within this page; the server takes letters, digits and '-'. */
export function scanNonce(): string {
  scanCount += 1
  return `scan-${Date.now().toString(36)}-${scanCount}`
}
