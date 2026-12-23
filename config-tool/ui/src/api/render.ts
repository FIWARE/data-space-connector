/** POST /api/render: the values tree the answers render to and its change since the last render (ADR 0030). */
import { api } from './client'
import type { StageId } from '../state/stageIds'
import type { Profile } from './profile'
import { clusterResult, type ScanResult } from './scan'

/** Where a leaf came from, mirroring `render.Provenance`. */
export interface Provenance {
  foundation: string
  answers: string[]
  fn: string
  target: number
  /** A hand edit of the loaded file the render keeps; `value` is then the kept scalar. */
  pinned: boolean
  /** A pinned leaf has a kept scalar; false when the loaded node is not one. */
  kept: boolean
  /** What the render would have written; set on a pinned leaf only. */
  rendered?: unknown
  /** The key of the list element the leaf lies in, for a list written by keyed elements. */
  element?: string
  /** `base` or `loaded` on a leaf of an element the render keeps but does not own. */
  origin?: 'base' | 'loaded'
}

/** One scalar of the tree; `path` is in roundtrip.ParsePath syntax. */
export interface Leaf {
  path: string
  value: unknown
  provenance: Provenance
}

/** How a leaf changed between two renders. */
export type ChangeStatus = 'added' | 'changed' | 'removed' | 'pinned'

/** One changed leaf, or a pinned keyed element (`list[field=key]`, values whole elements); a pinned one carries the two rendered values and, when it has one, the kept value. */
export interface Change {
  path: string
  status: ChangeStatus
  before?: unknown
  after?: unknown
  kept?: unknown
}

/** One foundation's changes, sorted by path. */
export interface ChangeGroup {
  foundation: string
  changes: Change[]
}

/** An answer id named for the UI with its bundle label and stage, mirroring the server's `answerLabel`; `label` is
 *  empty for an id the bundle does not know. */
export interface AnswerLabel {
  id: string
  label: string
  stage: StageId | typeof NO_STAGE
}

/** The stage the server sends for an id the bundle does not know, such as a feature switch's `feature.<id>`. */
export const NO_STAGE = ''

/** An AnswerLabel of an id the bundle knows, as a validated `inheritsFrom` source always is. */
export type KnownAnswerLabel = AnswerLabel & { stage: StageId }

/** Whether a pin is a given answer or a hand edit of the loaded file, mirroring `render.PinKind`. */
export const PinKind = { Answer: 'answer', Leaf: 'leaf' } as const
export type PinKind = (typeof PinKind)[keyof typeof PinKind]

/** One value that no longer follows what it derives from, mirroring the server's `pinBody` (ADR 0045). `id` is set on
 *  an answer pin, `path` on a leaf pin; `inherited` is what applies without the pin, "" when nothing derives. */
export interface Pin {
  kind: PinKind
  id?: string
  path?: string
  /** The kept value; null for a leaf whose loaded node is no scalar. */
  value: unknown
  inherited: unknown
  sources: AnswerLabel[]
  foundation: string
  label: string
  stage: StageId | typeof NO_STAGE
  /** Why a loaded table element the table no longer writes stays, e.g. a route still references it (ADR 0046). */
  reason?: string
}

/** An unanswered derived answer whose resolved value changed, mirroring `render.DerivedChange`; null is unresolved. */
export interface DerivedChange extends AnswerLabel {
  before: unknown
  after: unknown
}

/** A given answer kept while its derived value moved: *pinned, not updated*. `before`/`after` are the derived values,
 *  empty when nothing derives. */
export interface PinnedAnswer extends AnswerLabel {
  kept: unknown
  before: string
  after: string
}

/** What the answer change since the previous render did to the derived answers, mirroring `render.AnswerDiff`.
 *  Both lists are in foundation order and empty on the first render after a load, open or chart/version switch. */
export interface AnswerDiff {
  rederived: DerivedChange[]
  pinned: PinnedAnswer[]
}

/** How much a finding weighs; only an error blocks generate (ADR 0031), and `info` comes from the gate and L3 only (ADR 0049). */
export type Severity = 'error' | 'warning' | 'info'

/** The validation layer a finding comes from (ADR 0049); `cluster` is reserved for L4. */
export type Layer = 'schema' | 'rules' | 'render' | 'cluster'

/** One finding of a validation layer, mirroring `check.Finding`; `field` is the open-field id it points at. */
export interface Finding {
  rule: string
  severity: Severity
  layer: Layer
  stage: StageId
  field: string
  /** The other field of a host-collision or did-web-host finding. */
  related?: string
  message: string
  /** What breaks if the finding stays; fixed text, '' only when the server named none. */
  consequence: string
  /** The composed file's line of a schema finding, the template's line of a render finding. */
  line?: number
  /** The chart template a render finding points at. */
  template?: string
  /** The raw values path the finding concerns, shown as its detail. */
  path?: string
  /** The line of `path` in the composed file; the Expert editor puts the cursor there. */
  pathLine?: number
  /** A repository-relative doc path, optionally with an anchor. */
  doc: string
}

/** A tool-written table element of the loaded file the render drops, mirroring `render.Retired` (ADR 0046). */
export interface Retired {
  /** The verifier service id the element belonged to; '' when it names none. */
  service: string
  list: string
  key: string
}

/** A mechanism none of whose targets rendered, mirroring `render.Withheld` (ADR 0035); `field`, `value` and
 *  `foreignKey` are set for a collision only, `conflict` for a conflict only. */
export interface Withheld {
  reason: 'collision' | 'edited' | 'conflict'
  mechanism: string
  element: string
  list: string
  field?: string
  value?: unknown
  foreignKey?: string
  conflict?: string[]
}

/** Creator of a class-A Secret the chart writes itself (`model.SecretCreatorJob`). */
export const SECRET_CREATOR_JOB = 'job'

/** A Secret the values reference, mirroring `requirements.Secret`; the tool never creates or reads one. */
export interface RequiredSecret {
  /** Empty while Stage 1 leaves the namespace unanswered. */
  namespace?: string
  name: string
  keys: string[]
  purpose: string
  /** Set when the chart creates the Secret itself (ADR 0048); otherwise the user creates it before installing. */
  createdBy?: typeof SECRET_CREATOR_JOB
  rotation?: string
}

/** What a line of the values diff does, mirroring `export.DiffOp`. */
export type DiffOp = 'equal' | 'delete' | 'insert'

/** One line of the loaded-to-generated diff, mirroring `export.DiffLine`; line numbers are 1-based, 0 in the file
 *  that lacks the line, and `owned` marks a line of a marker run. */
export interface DiffLine {
  op: DiffOp
  text: string
  oldLine: number
  newLine: number
  owned: boolean
}

/** A run of 1-based lines, both ends included, mirroring `export.LineRange`. */
export interface LineRange {
  start: number
  end: number
}

/** Answer of POST /api/render; the groups are in bundle order and the first render diffs against an empty tree.
 *  Findings come with every render, also an unchanged one, and never fail it. */
export interface RenderResult {
  tree: { leaves: Leaf[]; withheld?: Withheld[]; truncated?: Record<string, number>; retired?: Retired[] }
  diff: { groups: ChangeGroup[] }
  derived: AnswerDiff
  pins: Pin[]
  findings: Finding[]
  secrets: RequiredSecret[]
  /** The file POST /api/generate writes onto the loaded source or a new path (ADR 0051). */
  values: string
  /** `values` against the loaded file; every line is inserted when nothing was loaded. */
  valuesDiff: DiffLine[]
  /** The lines of `values` that lie in a marker run. */
  owned: LineRange[]
  /** The file names Generate writes into the bundle directory (ADR 0052 § 1); the UI derives none itself. */
  bundleNames: BundleNames
}

/** The export bundle's file names, mirroring the server's `bundleNamesBody`. */
export interface BundleNames {
  values: string
  profile: string
  nextSteps: string
}

/** The session's cluster view a render checks the cluster rules against (ADR 0041); both parts are optional. */
export interface RenderCluster {
  scan?: ScanResult
  /** The user confirmed the scanned release of the target's namespace and name is the one being reopened. */
  reconfigure?: boolean
}

/** A render's cluster view plus where the profile is saved; `values` names that file in its header, as Generate does. */
export interface RenderOptions extends RenderCluster {
  profilePath?: string
}

/** POST /api/render. `sourceSha256` names the held load as on save; without it nothing is pinned.
 *  422 (invalid profile, stale load) arrives as ApiError. */
export function fetchRender(
  profile: Profile,
  sourceSha256?: string,
  signal?: AbortSignal,
  { scan, reconfigure, profilePath }: RenderOptions = {},
): Promise<RenderResult> {
  const body = { profile, sourceSha256, profilePath: profilePath || undefined, scan: clusterResult(scan), reconfigure: reconfigure || undefined }
  return api<RenderResult>('/render', { method: 'POST', body: JSON.stringify(body), signal })
}
