/** POST /api/generate: write the generated values.yaml and, when ADR 0051 § 6 allows it, repoint the profile at it. */
import { api } from './client'
import { dirName, joinPath, type Profile } from './profile'
import type { Finding, RenderCluster } from './render'
import { clusterResult } from './scan'

/** The 409 reason of a write onto another existing file, the one refusal that opening that file resolves. */
export const REASON_OUTPUT_EXISTS = 'output-exists'

/** File name of a new output next to the profile. */
export const DEFAULT_OUTPUT_NAME = 'values.yaml'

/** Where a write goes by default: the loaded file, else values.yaml, next to the profile; a bare name while unsaved. */
export function defaultOutput(profilePath?: string, loadedSource?: string): string {
  const name = loadedSource || DEFAULT_OUTPUT_NAME
  const dir = profilePath ? dirName(profilePath) : ''
  return dir === '' ? name : joinPath(dir, name)
}

/** A path written with a drive or a backslash, compared case-insensitively as Windows does. */
const WINDOWS_PATH = /^[A-Za-z]:|\\/

/** `path` as filepath.Clean leaves it, with `/` separators: no `.`, `..`, empty or trailing segments. */
function cleanPath(path: string): string {
  const slashed = path.replace(/\\/g, '/')
  const parts: string[] = []
  for (const part of slashed.split('/')) {
    if (part === '..') parts.pop()
    else if (part !== '.' && part !== '') parts.push(part)
  }
  const clean = (slashed.startsWith('/') ? '/' : '') + parts.join('/')
  return WINDOWS_PATH.test(path) ? clean.toLowerCase() : clean
}

/** Whether `output` names the loaded file next to the profile, however it is spelled, so Generate asks before
 *  overwriting it. A symlink to it is not seen here; the server still refuses any other existing file. */
export function isLoadedSource(output: string, profilePath?: string, loadedSource?: string): boolean {
  return !!loadedSource && cleanPath(output) === cleanPath(defaultOutput(profilePath, loadedSource))
}

/** Answer of a write, mirroring the server's `generateResponse`; `sourceSha256` and `profile` are set only when
 *  `profileUpdated`, `note` only when not. */
export interface GenerateResult {
  path: string
  /** The owned keys the write deleted, as file paths. */
  retired: string[]
  findings: Finding[]
  profileUpdated: boolean
  sourceSha256?: string
  profile?: Profile
  note?: string
}

/** What a generate writes and where: absolute paths, `profilePath` that of the saved profile. */
export interface GenerateRequest {
  profile: Profile
  sourceSha256?: string
  profilePath: string
  output: string
  cluster?: RenderCluster
}

/** POST /api/generate. 409 (another existing file, a changed source) and 422 (blocking findings, bad path) arrive
 *  as ApiError. */
export function generateValues({ profile, sourceSha256, profilePath, output, cluster = {} }: GenerateRequest): Promise<GenerateResult> {
  const body = { profile, sourceSha256, profilePath, output, scan: clusterResult(cluster.scan), reconfigure: cluster.reconfigure || undefined }
  return api<GenerateResult>('/generate', { method: 'POST', body: JSON.stringify(body) })
}
