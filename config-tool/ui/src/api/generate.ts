/** POST /api/generate: write the export bundle (values, profile, NEXT_STEPS.md) into one directory (ADR 0052). */
import { api } from './client'
import { dirName, joinPath, type Profile } from './profile'
import type { Finding, RenderCluster } from './render'
import { clusterResult } from './scan'

/** The 409 reason of a write onto another existing values file, the one refusal that opening that file resolves. */
export const REASON_OUTPUT_EXISTS = 'output-exists'
/** The 409 reason of a foreign profile or NEXT_STEPS.md in the directory, which a confirmed `overwrite` resolves. */
export const REASON_BUNDLE_EXISTS = 'bundle-exists'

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

/** Whether two paths name the same file or directory however they are spelled; symlinks are not seen here. */
export function samePath(a: string, b: string): boolean {
  return cleanPath(a) === cleanPath(b)
}

/** Whether `output` names the loaded file next to the saved profile, so Generate asks before overwriting it. A symlink
 *  to it is not seen here; the server still refuses any other existing values file. */
export function isLoadedSource(output: string, profilePath?: string, loadedSource?: string): boolean {
  return !!loadedSource && !!profilePath && samePath(output, joinPath(dirName(profilePath), loadedSource))
}

/** One file a bundle write wrote, mirroring the server's `writtenFile`. */
export interface WrittenFile {
  kind: 'values' | 'profile' | 'nextSteps'
  path: string
  action: 'created' | 'replaced'
}

/** Answer of a bundle write, mirroring the server's `generateResponse`: the profile in session is now `profilePath`,
 *  which differs from the request's on a save-as, and `note` says what a save-as left behind. */
export interface GenerateResult {
  path: string
  /** The owned keys the write deleted, as file paths. */
  retired: string[]
  findings: Finding[]
  profileUpdated: boolean
  sourceSha256?: string
  profile?: Profile
  note?: string
  files?: WrittenFile[]
  profilePath?: string
}

/** What a bundle write sends: absolute paths; `profilePath` is the session's profile, absent while unsaved. */
export interface GenerateRequest {
  profile: Profile
  sourceSha256?: string
  profilePath?: string
  dir: string
  overwrite?: boolean
  cluster?: RenderCluster
}

/** POST /api/generate in bundle mode. 409 (another existing file, a changed source, bundle-exists) and 422 (blocking
 *  findings, bad path) arrive as ApiError. */
export function generateBundle({ profile, sourceSha256, profilePath, dir, overwrite, cluster = {} }: GenerateRequest): Promise<GenerateResult> {
  const body = {
    profile,
    sourceSha256,
    profilePath: profilePath || undefined,
    dir,
    overwrite: overwrite || undefined,
    scan: clusterResult(cluster.scan),
    reconfigure: cluster.reconfigure || undefined,
  }
  return api<GenerateResult>('/generate', { method: 'POST', body: JSON.stringify(body) })
}
