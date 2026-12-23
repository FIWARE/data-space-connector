/** Save, open and list `.dscprofile.yaml` profiles through the loopback API (ADR 0025). */
import { emptyAnswers, type Answers, type AnswerValue, type FeatureState, type InfraChoice, type InfraSource, type Target } from '../state/answers'
import { withoutInvalidQuestions } from '../state/configuration'
import { reservedRefs, validAnswers } from '../state/foundations'
import { validInfrastructure } from '../state/infrastructure'
import { isFieldId, type FieldId } from '../state/openQuestions'
import type { AppState } from '../state/reducer'
import { api } from './client'
import type { LoadReport } from './load'

/** Suffix every profile path must end in; the server refuses any other. */
export const PROFILE_SUFFIX = '.dscprofile.yaml'
/** How every profile path field explains what it takes. */
export const PATH_HINT = `An absolute path ending in ${PROFILE_SUFFIX}.`
/** The server answers 409 when the path exists and `overwrite` is false. */
export const HTTP_CONFLICT = 409
/** `profile.FormatVersion`; the server sets it anyway. */
export const PROFILE_FORMAT = 1

/** The model bundle a profile was built with, mirroring `profile.ModelRef`. */
export interface ModelRef {
  chart: string
  version: string
  revision: number
}

/** The values file the overrides layer lives in; metadata only. */
export interface ProfileSource {
  file: string
  root: string
  sha256: string
}

export type { FeatureSource, FeatureState } from '../state/answers'

/** The `.dscprofile.yaml` content, mirroring `profile.Profile` in Go. `secrets` stays empty in CT-4.
 *  `catalogue` names the bundle the roles came from when that is not `model`; the server owns it. */
export interface Profile {
  format: number
  model: ModelRef
  catalogue?: ModelRef
  target: Target
  role?: string
  features?: Record<string, FeatureState>
  answers: Record<string, unknown> | null
  /** Stage 4's choices by dependency id; `answers` is left out while a dependency has none. */
  infrastructure?: Record<string, { mode: string; source?: InfraSource; answers?: Record<string, unknown> }>
  open: { field: string }[] | null
  source?: ProfileSource
  secrets: Record<string, unknown> | null
}

/** Answer of save and open; `report` is set when open restored the source next to the profile. */
export interface ProfileResponse {
  path: string
  profile: Profile
  report?: LoadReport
  notes: string[]
  /** Cleared answers open did not seed back, because an edited run keeps their keys (ADR 0051 § 8). */
  heldAnswers?: string[]
}

/** One recent profile, newest first; `savedAt` is RFC 3339. */
export interface RecentEntry {
  path: string
  name: string
  chartVersion: string
  savedAt: string
  role?: string
}

/** Answer of GET /api/profile/recent; `defaultDir` and `defaultName` are where a new profile goes by default. */
export interface RecentProfiles {
  entries: RecentEntry[]
  defaultDir: string
  /** The server's profile name for the requested release name (ADR 0052 § 1); the UI derives none itself. */
  defaultName: string
  notes: string[]
}

/** The profile the UI's state stands for; the server fills in format, model and secrets and owns `catalogue`.
 *  An answer with a format error is left out (a services table only loses its invalid rows), so one bad field does not
 *  make every profile request a 422. */
export function toProfile(state: AppState): Profile {
  const { target, role, features, values, infrastructure } = state.answers
  return {
    format: PROFILE_FORMAT,
    model: state.profileModel ?? { chart: target.chart, version: '', revision: 0 },
    catalogue: state.profileCatalogue,
    target,
    role,
    features,
    answers: withoutInvalidQuestions(validAnswers(values, state.foundations, reservedRefs(target)), state.questions),
    infrastructure: validInfrastructure(infrastructure, state.dependencies),
    open: state.open.map((field) => ({ field })),
    secrets: {},
  }
}

/** A profile's answers as the UI keeps them: strings, bools, numbers and lists; the server has checked each type. */
export function answerValues(answers: Profile['answers']): Record<string, AnswerValue> {
  return Object.fromEntries(Object.entries(answers ?? {}).filter((e): e is [string, AnswerValue] => isAnswerValue(e[1])))
}

function isAnswerValue(v: unknown): v is AnswerValue {
  return typeof v === 'string' || typeof v === 'boolean' || typeof v === 'number' || Array.isArray(v)
}

// The source must survive: a dropped one would turn a detected choice into a sticky user choice.
function infraChoices(infrastructure: Profile['infrastructure']): Record<string, InfraChoice> {
  return Object.fromEntries(
    Object.entries(infrastructure ?? {}).map(([dep, c]) => {
      const answers = answerValues(c.answers ?? null)
      return [dep, c.source ? { mode: c.mode, source: c.source, answers } : { mode: c.mode, answers }]
    }),
  )
}

/** The answers and markers a profile restores; the server has validated its open ids already. */
export function fromProfile(profile: Profile): { answers: Answers; open: FieldId[] } {
  const answers = emptyAnswers()
  answers.target = { ...answers.target, ...profile.target }
  answers.role = profile.role
  answers.features = profile.features ?? {}
  answers.values = answerValues(profile.answers)
  answers.infrastructure = infraChoices(profile.infrastructure)
  const open = (profile.open ?? []).map((q) => q.field).filter(isFieldId)
  return { answers, open: [...new Set(open)].sort() }
}

/** PUT /api/profile. The load the UI holds names the source; without one the profile references no values file.
 *  409 (exists, overwrite false) and 422 (bad path, invalid profile, stale load) arrive as ApiError. */
export function saveProfile(state: AppState, path: string, overwrite: boolean): Promise<ProfileResponse> {
  return api<ProfileResponse>('/profile', {
    method: 'PUT',
    body: JSON.stringify({ path, overwrite, profile: toProfile(state), sourceSha256: state.loaded?.sha256 }),
  })
}

/** POST /api/profile/open; 404 for a missing file, 422 for a bad path or an invalid profile. */
export function openProfile(path: string, signal?: AbortSignal): Promise<ProfileResponse> {
  return api<ProfileResponse>('/profile/open', { method: 'POST', body: JSON.stringify({ path }), signal })
}

/** GET /api/profile/recent; `releaseName` names the release `defaultName` is derived from. */
export function fetchRecent(signal?: AbortSignal, releaseName?: string): Promise<RecentProfiles> {
  const query = releaseName ? `?${new URLSearchParams({ releaseName })}` : ''
  return api<RecentProfiles>(`/profile/recent${query}`, { signal })
}

/** `dir` joined with `name`, using the separator `dir` already uses, so a Windows directory stays one. */
export function joinPath(dir: string, name: string): string {
  if (dir === '') return name
  const sep = dir.includes('\\') && !dir.includes('/') ? '\\' : '/'
  return dir.endsWith(sep) ? dir + name : dir + sep + name
}

/** A Windows drive with nothing after it, such as `C:`. */
const DRIVE = /^[A-Za-z]:$/

/** The directory of `path` without a trailing separator, the root itself (`/`, `C:\\`) for a file in it; '' for a
 *  bare file name. */
export function dirName(path: string): string {
  const end = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'))
  if (end < 0) return ''
  const dir = path.slice(0, end)
  return dir === '' || DRIVE.test(dir) ? path.slice(0, end + 1) : dir
}

/** Where a first save goes by default: `name`, the server's default name, in `dir`. */
export function defaultProfilePath(dir: string, name: string): string {
  return joinPath(dir, name)
}

/** The file name without directory and suffix, as the recent list and the title bar name a profile. */
export function profileName(path: string): string {
  const base = path.split(/[\\/]/).pop() ?? path
  return base.endsWith(PROFILE_SUFFIX) ? base.slice(0, -PROFILE_SUFFIX.length) : base
}

const MINUTE_MS = 60_000
const HOUR_MS = 60 * MINUTE_MS
const DAY_MS = 24 * HOUR_MS
const MONTH_MS = 30 * DAY_MS
const YEAR_MS = 365 * DAY_MS
const relativeTime = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })

/** `savedAt` relative to `now`, in the largest unit that fits. */
export function sinceSaved(savedAt: string, now: number = Date.now()): string {
  const elapsed = Date.parse(savedAt) - now
  if (Number.isNaN(elapsed)) return savedAt
  if (Math.abs(elapsed) < HOUR_MS) return relativeTime.format(Math.round(elapsed / MINUTE_MS), 'minute')
  if (Math.abs(elapsed) < DAY_MS) return relativeTime.format(Math.round(elapsed / HOUR_MS), 'hour')
  if (Math.abs(elapsed) < MONTH_MS) return relativeTime.format(Math.round(elapsed / DAY_MS), 'day')
  if (Math.abs(elapsed) < YEAR_MS) return relativeTime.format(Math.round(elapsed / MONTH_MS), 'month')
  return relativeTime.format(Math.round(elapsed / YEAR_MS), 'year')
}
