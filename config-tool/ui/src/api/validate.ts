/** POST /api/validate/layers: the gate over L1 schema, L2 rules and L3 helm render (ADR 0049). */
import { api } from './client'
import type { Profile } from './profile'
import type { Finding, Layer, RenderCluster } from './render'
import { clusterResult } from './scan'

/** Whether a layer ran, mirroring `gate.LayerStatus`; `reason` says why not, or which part of it was skipped. */
export interface LayerStatus {
  layer: Layer
  ran: boolean
  reason?: string
}

/** Answer of POST /api/validate/layers, mirroring `gate.Result`: findings sorted as `check.Sort`, secrets redacted. */
export interface ValidationResult {
  findings: Finding[]
  /** Any error finding; warnings and info never block generating values.yaml. */
  blocking: boolean
  layers: LayerStatus[]
}

/** POST /api/validate/layers with the body of POST /api/render; L3 may take seconds, so the caller runs it on demand.
 *  422 (invalid profile, stale load) arrives as ApiError. */
export function fetchValidation(
  profile: Profile,
  sourceSha256?: string,
  signal?: AbortSignal,
  cluster: RenderCluster = {},
): Promise<ValidationResult> {
  const body = { profile, sourceSha256, scan: clusterResult(cluster.scan), reconfigure: cluster.reconfigure || undefined }
  return api<ValidationResult>('/validate/layers', { method: 'POST', body: JSON.stringify(body), signal })
}
