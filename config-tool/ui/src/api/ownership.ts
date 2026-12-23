/** POST /api/ownership: other releases, refused cluster-wide dependencies, collisions and free names (ADR 0041). */
import { api } from './client'
import type { Profile } from './profile'
import { clusterResult, type ScanFinding, type ScanResult, type Suggestion as DetectSuggestion } from './scan'

/** Why `bundled` is refused, `ownership.Reason`. */
export const RefusalReason = {
  OtherRelease: 'otherRelease',
  ForeignController: 'foreignController',
  Declared: 'declared',
} as const
export type RefusalReason = (typeof RefusalReason)[keyof typeof RefusalReason]

/** How an existing release collides with the target, `ownership.Collision`. */
export const Collision = {
  OtherNamespace: 'otherNamespace',
  NamespaceTaken: 'namespaceTaken',
  OtherChart: 'otherChart',
  SameRelease: 'sameRelease',
  Unmanaged: 'unmanaged',
  Uninstalled: 'uninstalled',
} as const
export type Collision = (typeof Collision)[keyof typeof Collision]

/** The collisions *Reconfigure the existing release* confirms, `ownership.Collision.Reconfigurable`. */
export const RECONFIGURABLE: readonly Collision[] = [Collision.SameRelease, Collision.Unmanaged]

/** How a release was found, `cluster.SourceHelm` / `cluster.SourceLabels`. */
export const ReleaseSource = { Helm: 'helm', Labels: 'labels' } as const
export type ReleaseSource = (typeof ReleaseSource)[keyof typeof ReleaseSource]

/** Whether r was found by its labels only, i.e. applied without Helm (e.g. by Argo CD). */
export function appliedWithoutHelm(r: { sources?: string[] }): boolean {
  const sources = r.sources ?? []
  return sources.includes(ReleaseSource.Labels) && !sources.includes(ReleaseSource.Helm)
}

/** A release of a bundled chart, mirroring `ownership.Release`. */
export interface Release {
  name: string
  namespace: string
  chart: string
  version?: string
  state?: string
  /** How it was found, sorted `ReleaseSource` values. */
  sources?: ReleaseSource[]
}

/** Why one dependency may not be bundled, mirroring `ownership.Refusal`; only a verified one blocks `bundled`. */
export interface Refusal {
  dependency: string
  reasons: RefusalReason[]
  releases?: Release[]
  controllers?: ScanFinding[]
  verified: boolean
}

/** One existing release that collides with the target, mirroring `ownership.TargetCollision`. */
export interface TargetCollision {
  kind: Collision
  release: Release
}

/** A free namespace and release name, mirroring `ownership.Suggestion`. */
export interface FreeTarget {
  namespace: string
  releaseName: string
}

/** Answer of POST /api/ownership; lists and maps are never null, `freeTarget` is null when the target is free. */
export interface Ownership {
  otherReleases: Release[]
  /** By dependency id. */
  refusals: Record<string, Refusal>
  /** By dependency id; Stage 4 applies them only to a settled scan. */
  suggestions: Record<string, DetectSuggestion>
  /** Dependencies whose effective mode is a `bundled` turned on by the loaded file. */
  loadedBundled: string[]
  collisions: TargetCollision[]
  freeTarget: FreeTarget | null
}

/** POST /api/ownership; `scan` may be a names-free lookup. 422 for an invalid profile or an unknown source. */
export async function fetchOwnership(
  profile: Profile,
  sourceSha256?: string,
  scan?: ScanResult,
  signal?: AbortSignal,
): Promise<Ownership> {
  const body = { profile, sourceSha256, scan: clusterResult(scan) }
  return api<Ownership>('/ownership', { method: 'POST', body: JSON.stringify(body), signal })
}
