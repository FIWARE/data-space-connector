/** POST /api/prerequisites: the cluster-wide prerequisites a profile needs but the last scan did not find (ADR 0029). */
import { api } from './client'
import type { Profile } from './profile'
import type { ScanResult } from './scan'

/** Why a prerequisite counts as missing, `prerequisites.Reason`; `unknown` also covers a probe that could not check. */
export const Reason = {
  NotScanned: 'notScanned',
  NotFound: 'notFound',
  NoController: 'noController',
  OwnRelease: 'ownRelease',
  Unknown: 'unknown',
} as const
export type Reason = (typeof Reason)[keyof typeof Reason]

/** The upstream chart that installs a dependency once, mirroring `model.InstallSpec`; nothing in the tool runs it. */
export interface InstallSpec {
  repo: string
  repoURL: string
  chart: string
  version: string
  release: string
  namespace: string
  set?: string[]
  /** One line on why the dependency lives outside the connector's release. */
  why: string
  doc: string
}

/** One missing prerequisite, mirroring `prerequisites.Prerequisite`; `commands` are the lines shown and copied. */
export interface Prerequisite {
  dependency: string
  title: string
  reason: Reason
  probe: string
  install: InstallSpec
  commands: string[]
}

/** POST /api/prerequisites. Without a scan every one in mode cluster is `notScanned`; 422 for an invalid profile. */
export async function fetchPrerequisites(profile: Profile, scan?: ScanResult, signal?: AbortSignal): Promise<Prerequisite[]> {
  // The server decodes the scan strictly as `cluster.Result`, so the UI-only fields stay behind.
  const body = { profile, scan: scan && { reachable: scan.reachable, reason: scan.reason, probes: scan.probes } }
  const res = await api<{ prerequisites: Prerequisite[] }>('/prerequisites', { method: 'POST', body: JSON.stringify(body), signal })
  return res.prerequisites
}
