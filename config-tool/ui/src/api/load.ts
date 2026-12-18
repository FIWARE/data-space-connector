/** POST /api/load: uploads an existing values.yaml and returns its load report (ADR 0024). */
import { api } from './client'

/** Content type of the upload; set explicitly because the client defaults a body to JSON. */
export const CONTENT_TYPE_YAML = 'application/yaml'
/** Query parameter carrying the file's name. */
export const QUERY_NAME = 'name'
/** Query parameter naming where the chart's values sit; absent lets the server detect it. */
export const QUERY_ROOT = 'root'
/** Query flag of a re-read of the session's file: the server keeps the file's evidence of tool-written elements (ADR 0046). */
export const QUERY_REREAD = 'reread'

/** Where the report's chart version comes from. */
export const VersionSource = { Header: 'header', Latest: 'latest' } as const
export type VersionSource = (typeof VersionSource)[keyof typeof VersionSource]

/** How the report's root was chosen. */
export const RootSource = { Detected: 'detected', Requested: 'requested' } as const
export type RootSource = (typeof RootSource)[keyof typeof RootSource]

/** Which class of leaf set an answer; an owned leaf always wins. */
export type Origin = 'owned' | 'recognized'

/** One leaf or skipped pair; `line` is the file line, `value` a display preview. */
export interface LoadEntry {
  path: string
  line: number
  value: string
  answer?: string
  note?: string
}

/** Lengths of the four lists; `total` is their sum. */
export interface LoadCounts {
  owned: number
  recognized: number
  unknown: number
  skipped: number
  total: number
}

/** A back-derived answer; `value` is a bool for toggles. `stage` is a StageId value. */
export interface DerivedAnswer {
  id: string
  stage: string
  value: boolean | string | number
  paths: string[]
  from: Origin
  /** The value equals the one its question inherits (ADR 0045); a fresh load does not seed it, so it stays unpinned. */
  inherited?: boolean
}

/** An owned marker; `underived` lists the answer ids no owned leaf derived. */
export interface OwnedMarker {
  path: string
  line: number
  answerIds: string[]
  underived: string[]
}

/** Body of POST /api/load, mirroring `load.Report` in Go. */
export interface LoadReport {
  source: string
  chart: string
  /** Why the file was read as data-space-connector; absent when its header or its keys named the chart. */
  chartNote?: string
  chartVersion: string
  chartVersionFrom: VersionSource
  chartVersionNote?: string
  /** Where the chart's values sit, e.g. `dsc` when another chart wraps them; '' is the whole file. */
  root: string
  rootFrom: RootSource
  /** Mappings that hold chart keys, best first. */
  rootCandidates: string[]
  generated: boolean
  /** SHA-256 of the uploaded bytes; a profile save names the load it references by it. */
  sha256: string
  counts: LoadCounts
  owned: LoadEntry[]
  recognized: LoadEntry[]
  unknown: LoadEntry[]
  skipped: LoadEntry[]
  answers: DerivedAnswer[]
  markers: OwnedMarker[]
  /** Why a session profile sent with the file kept only its stored evidence of tool-written elements (ADR 0046). */
  notes?: string[]
}

/** Options of one upload; without `root` the server detects where the chart's values sit. */
export interface LoadOptions {
  signal?: AbortSignal
  root?: string
  /** The session's file read again, not a new configuration. */
  reread?: boolean
}

/** Uploads `file` as is, never decoded, so a BOM or invalid UTF-8 reaches the server untouched.
 *  413 (too large) and 422 (not one YAML document, or a root that is not a mapping) arrive as ApiError. */
export function loadValues(file: File, { signal, root, reread }: LoadOptions = {}): Promise<LoadReport> {
  const rootParam = root === undefined ? '' : `&${QUERY_ROOT}=${encodeURIComponent(root)}`
  const rereadParam = reread ? `&${QUERY_REREAD}` : ''
  return api<LoadReport>(`/load?${QUERY_NAME}=${encodeURIComponent(file.name)}${rootParam}${rereadParam}`, {
    method: 'POST',
    headers: { 'Content-Type': CONTENT_TYPE_YAML },
    body: file,
    signal,
  })
}
