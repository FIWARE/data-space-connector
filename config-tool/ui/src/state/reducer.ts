/** The store's state and its pure transition function. */
import { VersionSource, type LoadReport } from '../api/load'
import { answerValues, fromProfile, type ModelRef, type Profile } from '../api/profile'
import type { FeatureQuestions, Page } from '../api/configuration'
import type { Foundation } from '../api/foundations'
import type { Dependency } from '../api/infrastructure'
import type { ChartSwitch, RoleChange } from '../api/roles'
import type { ProbeStatus, ScanResult, Suggestion } from '../api/scan'
import type { Trial } from '../api/trial'
import { questionFeature } from './configuration'
import { TIR_ADDRESS_ID, type TirCheck } from './dataspace'
import { dropMismatched, featureAnswers, reservedRefs, type RolePreset } from './foundations'
import { declaredInfrastructure, setInfraAnswer, setInfraMode } from './infrastructure'
import { emptyAnswers, Environment, type Answers, type AnswerValue, type FeatureState, type InfraChoice, type Session, type Target } from './answers'
import { answerFieldId, answerId, fieldStage, infraField, isAnswerFieldId, isInfraFieldId, type FieldId, type FocusId } from './openQuestions'
import { applyDetection, hiddenDependencies, resetDetected, ScanSlot, ScanStatus, type ScanKey, type ScanState } from './scan'
import { FIRST_STAGE, StageId } from './stageIds'

/** Store contents; `entered` is false while S0 (Start) is shown. */
export interface AppState {
  entered: boolean
  stage: StageId
  visited: readonly StageId[]
  answers: Answers
  session: Session
  /** Report of the opened values.yaml; kept outside `answers` until later epics own its answers. */
  loaded?: LoadReport
  /** The opened file itself, so it can be re-read with another root; never decoded. */
  loadedFile?: File
  /** The Expert view covers the current stage; any stage jump closes it. */
  expert: boolean
  /** Where the Expert editor should put its cursor once shown; the editor clears it with `expertFocusDone`. */
  expertFocus?: ExpertFocus
  /** A root re-read is in flight; kept here so the picker stays disabled when Review remounts. */
  rereading: boolean
  /** Fields marked "ask later", sorted by id as the profile's `open`. */
  open: readonly FieldId[]
  /** A field its stage should focus once shown; the stage clears it with `focusDone`. */
  focus?: FocusId
  /** Where this configuration was last saved or opened from; ⌘S saves there in place. */
  profilePath?: string
  /** The bundle the profile was built with; the server keeps it while no chart version is answered. */
  profileModel?: ModelRef
  /** The bundle the role catalogue came from when that is not `profileModel`; the server recomputes it on save. */
  profileCatalogue?: ModelRef
  /** Notes of the last open or save (source changed or missing, older revision); Review shows them. */
  profileNotes?: readonly string[]
  /** Cleared answers the last open did not seed back; their keys stay in the file until Review's *Remove* (ADR 0051 § 8). */
  heldAnswers?: readonly string[]
  /** The bundled local trial; set only by `trialStarted`, any other start over drops it. */
  trial?: Trial
  /** A role switched the chart and cleared its version; Stage 1 asks for it instead of preselecting latest. */
  versionOpen: boolean
  /** One-shot notice of the last role pick that switched the chart; any stage jump drops it. */
  chartSwitch?: ChartSwitch
  /** One-shot notice of a role cleared by a chart change on Stage 1; any stage jump drops it. */
  roleCleared?: RoleCleared
  /** Role changes applied since this configuration was started or opened; session history Review lists (ADR 0029). */
  roleChanges: readonly AppliedRoleChange[]
  /** The foundations of the target chart once fetched; Review names marked answers by their labels. */
  foundations?: readonly Foundation[]
  /** Stage 6's question definitions per feature of the target chart, loaded with the foundations (ADR 0044). */
  questions?: readonly FeatureQuestions[]
  /** The Stage 6 pages of the current profile in dependency order, as the server last listed them. */
  pages?: readonly Page[]
  /** The services table's allowed public hosts resolved over the answers, as the server last listed them with the pages. */
  serviceHosts?: Readonly<Record<string, string>>
  /** Why the last POST /api/configuration failed; cleared by the next success. */
  pagesError?: string
  /** The feature whose page Stage 6 shows; the first page while unset or gone. */
  configurationPage?: string
  /** Stage 4's dependencies of the target chart once fetched; the rail counts their open questions. */
  dependencies?: readonly Dependency[]
  /** The target chart's role presets by role id once fetched; they decide the features a profile has not recorded. */
  rolePresets?: Readonly<Record<string, RolePreset>>
  /** The last TIR check of this session; read it through `tirCheckOf`, which tells a stale one apart. */
  tirCheck?: TirCheck
  /** The user confirmed that the scanned release of this namespace and name is the one being reconfigured; session
   *  state, dropped with the scan whenever the target changes (ADR 0041). */
  reconfigure?: ReleaseRef
  /** Bumped by every edit of the session's overrides layer, so the render and the pages are fetched again (ADR 0047). */
  overridesRevision: number
}

/** A key a finding sends the Expert editor to; `line` is its 1-based line in the composed file when known. */
export interface ExpertFocus {
  path: string
  line?: number
}

/** A release by namespace and name. */
export interface ReleaseRef {
  namespace: string
  releaseName: string
}

/** A confirmed role change and the chart switch it made, if any. */
export interface AppliedRoleChange {
  change: RoleChange
  chartSwitch: ChartSwitch | null
  /** The old chart's dependencies, which name the dropped infrastructure choices once the new chart's are loaded. */
  dependencies?: readonly Dependency[]
}

/** A role that no longer fits the target chart, cleared by a chart change. */
export interface RoleCleared {
  role: string
  fromChart: string
  toChart: string
}

/** Every change the UI can make to the store. */
export type Action =
  | { type: 'newConfiguration' }
  | { type: 'goTo'; stage: StageId }
  | { type: 'setTarget'; target: Partial<Target> }
  | { type: 'setSession'; session: Partial<Session> }
  | { type: 'fileLoaded'; report: LoadReport; file: File }
  | { type: 'rootRereadStarted' }
  | { type: 'rootChanged'; report: LoadReport; file: File }
  | { type: 'rootRereadFailed' }
  | { type: 'openExpert'; focus?: ExpertFocus }
  | { type: 'expertFocusDone' }
  | { type: 'toggleOpen'; field: FieldId }
  | { type: 'focusField'; field: FocusId }
  | { type: 'focusDone' }
  | { type: 'overridesChanged' }
  | { type: 'profileOpened'; path: string; profile: Profile; report?: LoadReport; notes: readonly string[]; heldAnswers?: readonly string[] }
  // A generate that repointed the profile at the written file; `report` is that file's load, re-read by opening the profile.
  | { type: 'valuesGenerated'; path: string; profile: Profile; sourceSha256: string; report?: LoadReport; heldAnswers?: readonly string[] }
  | { type: 'profileSaved'; path: string; profile: Profile; notes: readonly string[] }
  | { type: 'trialStarted'; trial: Trial }
  | { type: 'roleApplied'; profile: Profile; chartSwitch: ChartSwitch | null; change: RoleChange | null }
  | { type: 'featuresChanged'; features: Record<string, FeatureState> }
  | { type: 'setAnswer'; id: string; value: AnswerValue }
  | { type: 'tirChecked'; check: TirCheck }
  // Without `questions` the loaded ones stay; Stage 3 re-fetches the foundations alone.
  | { type: 'foundationsLoaded'; foundations: readonly Foundation[]; questions?: readonly FeatureQuestions[] }
  | { type: 'pagesLoaded'; pages: readonly Page[]; serviceHosts?: Readonly<Record<string, string>> }
  | { type: 'pagesFailed'; message: string }
  | { type: 'showPage'; feature: string }
  | { type: 'infrastructureLoaded'; dependencies: readonly Dependency[] }
  | { type: 'infrastructureFailed' }
  | { type: 'rolesLoaded'; presets: Readonly<Record<string, RolePreset>> }
  | { type: 'setInfraMode'; dependency: string; mode: string }
  | { type: 'setInfraAnswer'; dependency: string; question: string; value: AnswerValue }
  // The scan actions fill `slot`, Stage 4's scan when absent.
  | { type: 'scanStarted'; key: ScanKey; id: string; slot?: ScanSlot }
  | { type: 'scanProbe'; id: string; probe: string; status: ProbeStatus; slot?: ScanSlot }
  | { type: 'scanFinished'; id: string; result: ScanResult; slot?: ScanSlot }
  | { type: 'scanFailed'; id: string; error: string; slot?: ScanSlot }
  | { type: 'scanAborted'; id: string; slot?: ScanSlot }
  | { type: 'setReconfigure'; confirmed: boolean }
  | { type: 'applyDetection'; suggestions: Record<string, Suggestion>; hidden: readonly string[] }

/** The state before anything was chosen on S0. */
export const initialState: AppState = {
  entered: false,
  stage: FIRST_STAGE,
  visited: [],
  answers: emptyAnswers(),
  session: {},
  expert: false,
  rereading: false,
  open: [],
  versionOpen: false,
  roleChanges: [],
  overridesRevision: 0,
}

function visit(visited: readonly StageId[], stage: StageId): readonly StageId[] {
  return visited.includes(stage) ? visited : [...visited, stage]
}

function goTo(state: AppState, stage: StageId): AppState {
  return { ...state, stage, visited: visit(state.visited, stage), expert: false, expertFocus: undefined, chartSwitch: undefined, roleCleared: undefined }
}

function toggle(open: readonly FieldId[], field: FieldId): readonly FieldId[] {
  return open.includes(field) ? open.filter((f) => f !== field) : [...open, field].sort()
}

// A new or opened configuration starts over; the kubeconfig path is kept, the old context pick is not.
// The profile is dropped too, so ⌘S never overwrites the previous profile with an unrelated configuration.
function startOver(state: AppState, stage: StageId, answers: Answers, loaded?: LoadReport, loadedFile?: File): AppState {
  return {
    ...state,
    entered: true,
    stage,
    visited: [stage],
    answers,
    session: { ...state.session, chosenContext: undefined, scan: undefined, lookup: undefined },
    loaded,
    loadedFile,
    expert: false,
    expertFocus: undefined,
    open: [],
    focus: undefined,
    profilePath: undefined,
    profileModel: undefined,
    profileCatalogue: undefined,
    profileNotes: undefined,
    heldAnswers: undefined,
    trial: undefined,
    versionOpen: false,
    chartSwitch: undefined,
    roleCleared: undefined,
    roleChanges: [],
    foundations: undefined,
    questions: undefined,
    pages: undefined,
    serviceHosts: undefined,
    pagesError: undefined,
    configurationPage: undefined,
    dependencies: undefined,
    tirCheck: undefined,
    reconfigure: undefined,
  }
}

// The trial is a fixed development configuration that lands on Review; stages 1–6 are skipped, so none is visited.
function trialStarted(state: AppState, trial: Trial): AppState {
  const answers = emptyAnswers()
  answers.target.environment = Environment.Development
  return { ...startOver(state, StageId.Review, answers), trial }
}

// The recorded root is used for an opened profile's source, so there is no file to re-read under another one.
// A saved role without a chart version came from a chart switch, so its version is asked, not guessed.
function profileOpened(state: AppState, action: Extract<Action, { type: 'profileOpened' }>): AppState {
  const { answers, open } = fromProfile(action.profile)
  return {
    ...startOver(state, StageId.Review, answers, action.report),
    open,
    profilePath: action.path,
    profileModel: action.profile.model,
    profileCatalogue: action.profile.catalogue,
    profileNotes: action.notes,
    heldAnswers: action.heldAnswers,
    versionOpen: answers.role !== undefined && answers.target.chartVersion === '',
  }
}

// The server's slot is now the written file, so the old upload can no longer be re-read and the layer's listings are stale.
// Without a fresh report the held one is pointed at the written file, so the next request names the right load,
// and the held answers stay as they were, since only the reopen that brings the report recomputes them.
// `path` is the profile the bundle wrote, which a save-as into another directory makes the session's (ADR 0052).
function valuesGenerated(state: AppState, { path, profile, sourceSha256, report, heldAnswers }: Extract<Action, { type: 'valuesGenerated' }>): AppState {
  const source = profile.source
  const patched = state.loaded && source && { ...state.loaded, source: source.file, root: source.root, sha256: sourceSha256 }
  return {
    ...state,
    loaded: report ?? patched,
    loadedFile: undefined,
    profilePath: path,
    profileModel: profile.model,
    profileCatalogue: profile.catalogue,
    heldAnswers: report ? heldAnswers : state.heldAnswers,
    overridesRevision: state.overridesRevision + 1,
  }
}

// The first pick has no change to record. A chart switch takes the answers the server carried and drops the rest; a
// preset that keeps the chart keeps the client's, since the request left out the ones still being typed.
function roleApplied(state: AppState, { profile, chartSwitch, change }: Extract<Action, { type: 'roleApplied' }>): AppState {
  const target = { ...state.answers.target, chart: profile.target.chart, chartVersion: profile.target.chartVersion }
  const dropped = new Set<FieldId>((chartSwitch?.droppedAnswers ?? []).map(answerFieldId))
  const values = chartSwitch ? answerValues(profile.answers) : state.answers.values
  // Modes are per chart, so a chart switch drops every infrastructure choice and marker.
  const infrastructure = chartSwitch ? {} : state.answers.infrastructure
  const next: AppState = {
    ...state,
    answers: { ...state.answers, target, role: profile.role, features: profile.features ?? {}, values, infrastructure },
    open: state.open.filter((field) => !dropped.has(field) && !(chartSwitch && isInfraFieldId(field))),
    foundations: chartSwitch ? undefined : state.foundations,
    questions: chartSwitch ? undefined : state.questions,
    pages: chartSwitch ? undefined : state.pages,
    serviceHosts: chartSwitch ? undefined : state.serviceHosts,
    pagesError: chartSwitch ? undefined : state.pagesError,
    dependencies: chartSwitch ? undefined : state.dependencies,
    profileModel: profile.model,
    profileCatalogue: profile.catalogue,
    versionOpen: chartSwitch !== null || state.versionOpen,
    chartSwitch: chartSwitch ?? undefined,
    roleCleared: undefined,
    roleChanges: change ? [...state.roleChanges, { change, chartSwitch, dependencies: chartSwitch ? state.dependencies : undefined }] : state.roleChanges,
  }
  // A chart switch leaves no choice behind, and its old bundle's suggestions must not be re-applied.
  return withoutHiddenDetected(scanTargetChanged(state.answers.target, next))
}

// Every role deploys exactly one chart, so a chart change drops the role rather than leave one the server refuses.
// The answers go too: which ids the new chart declares is only known once its foundations arrive, and an undeclared
// one would make every profile request a 422. A role pick that switches charts carries them (ADR 0029).
function setTarget(state: AppState, change: Partial<Target>): AppState {
  return scanTargetChanged(state.answers.target, targetSet(state, change))
}

function targetSet(state: AppState, change: Partial<Target>): AppState {
  const before = state.answers.target
  const target = { ...before, ...change }
  const chartChanged = target.chart !== before.chart
  const versionOpen = state.versionOpen && !chartChanged && !change.chartVersion
  if (!chartChanged) return { ...state, answers: { ...state.answers, target }, versionOpen }
  const role = state.answers.role
  return {
    ...state,
    answers: { ...state.answers, target, role: undefined, features: {}, values: {}, infrastructure: {} },
    open: state.open.filter((field) => !isAnswerFieldId(field) && !isInfraFieldId(field)),
    foundations: undefined,
    questions: undefined,
    pages: undefined,
    serviceHosts: undefined,
    pagesError: undefined,
    dependencies: undefined,
    profileCatalogue: undefined,
    versionOpen,
    chartSwitch: undefined,
    roleCleared: role === undefined ? undefined : { role, fromChart: before.chart, toChart: target.chart },
  }
}

/** The Target fields besides the context and the type that a scan's key holds. */
const SCAN_TARGET_FIELDS = ['releaseName', 'namespace', 'chart', 'chartVersion'] as const

function withInfrastructure(state: AppState, infrastructure: Record<string, InfraChoice>): AppState {
  return infrastructure === state.answers.infrastructure ? state : { ...state, answers: { ...state.answers, infrastructure } }
}

function withoutScan(state: AppState, slot: ScanSlot = ScanSlot.Scan): AppState {
  return state.session[slot] === undefined ? state : { ...state, session: { ...state.session, [slot]: undefined } }
}

// A confirmation names the scanned release, so it goes with the scan whenever the target's key changes.
function targetKeyChanged(state: AppState): AppState {
  const next = withoutScan(state)
  return next.reconfigure === undefined ? next : { ...next, reconfigure: undefined }
}

// Any change of the scan's key makes the scan stale, so ownership is never judged against an old release. Detected
// choices belong to the cluster that produced them: another context or target type resets them (ADR 0038 decision 7).
// The lookup answers for the cluster alone, so only another cluster drops it.
function scanTargetChanged(before: Target, next: AppState): AppState {
  const after = next.answers.target
  const otherCluster = after.context !== before.context || after.type !== before.type
  if (!otherCluster && SCAN_TARGET_FIELDS.every((f) => after[f] === before[f])) return next
  if (!otherCluster) return targetKeyChanged(next)
  const reset = withInfrastructure(next, resetDetected(next.answers.infrastructure, next.dependencies))
  return withoutScan(targetKeyChanged(reset), ScanSlot.Lookup)
}

// The kubeconfig picks the cluster as much as the context does; its first prefill is no change of mind.
function setSession(state: AppState, change: Partial<Session>): AppState {
  const next = { ...state, session: { ...state.session, ...change } }
  const before = state.session.kubeconfig
  if (!('kubeconfig' in change) || (next.session.kubeconfig ?? '') === (before ?? '')) return next
  const reset = before === undefined ? next : withInfrastructure(next, resetDetected(next.answers.infrastructure, next.dependencies))
  return withoutScan(targetKeyChanged(reset), ScanSlot.Lookup)
}

// Render is not feature-gated yet, so a detected choice on a dependency Stage 4 hides would render unseen.
function withoutHiddenDetected(state: AppState): AppState {
  const hidden = new Set(hiddenDependencies(state.dependencies, featureAnswers(state)))
  return withInfrastructure(state, resetDetected(state.answers.infrastructure, state.dependencies, (id) => hidden.has(id)))
}

// Events of another or an aborted scan are stale.
function withScan(state: AppState, slot: ScanSlot, id: string, update: (scan: ScanState) => ScanState): AppState {
  const scan = state.session[slot]
  if (scan?.id !== id || scan.status !== ScanStatus.Scanning) return state
  return { ...state, session: { ...state.session, [slot]: update(scan) } }
}

// Only a release of the target's own namespace and name can be confirmed; without both there is nothing to confirm.
function setReconfigure(state: AppState, confirmed: boolean): AppState {
  const { namespace, releaseName } = state.answers.target
  if (confirmed && namespace !== '' && releaseName !== '') return { ...state, reconfigure: { namespace, releaseName } }
  return state.reconfigure === undefined ? state : { ...state, reconfigure: undefined }
}

// An empty value or list is no answer, so clearing a field leaves the chart default in place.
function setAnswer(values: Record<string, AnswerValue>, id: string, value: AnswerValue): Record<string, AnswerValue> {
  if (value !== '' && !(Array.isArray(value) && value.length === 0)) return { ...values, [id]: value }
  return Object.fromEntries(Object.entries(values).filter(([key]) => key !== id))
}

// A chart version that no longer declares an answer drops it and its marker; the server would refuse both. Until the
// questions are known nothing is dropped, since a question answer is not among the foundations.
function foundationsLoaded(state: AppState, foundations: readonly Foundation[], loaded?: readonly FeatureQuestions[]): AppState {
  const questions = loaded ?? state.questions
  const declared = new Set([...foundations.map((f) => f.id), ...(questions ?? []).flatMap((f) => f.questions.map((q) => q.answerId))])
  const keep = (id: string) => questions === undefined || declared.has(id)
  const values = Object.fromEntries(Object.entries(state.answers.values).filter(([id]) => keep(id)))
  const open = state.open.filter((field) => !isAnswerFieldId(field) || keep(answerId(field)))
  const pruned = Object.keys(values).length !== Object.keys(state.answers.values).length
  // Unchanged answers and markers keep their objects, so loading the foundations does not make the saved profile stale.
  return {
    ...state,
    foundations,
    questions,
    answers: pruned ? { ...state.answers, values } : state.answers,
    open: open.length === state.open.length ? state.open : open,
  }
}

// As with foundations, what the chart version does not declare goes, markers included; the server would refuse it.
function infrastructureLoaded(state: AppState, dependencies: readonly Dependency[]): AppState {
  const infrastructure = declaredInfrastructure(state.answers.infrastructure, dependencies)
  const open = state.open.filter((field) => !isInfraFieldId(field) || declaresField(dependencies, field))
  return {
    ...state,
    dependencies,
    answers: infrastructure === state.answers.infrastructure ? state.answers : { ...state.answers, infrastructure },
    open: open.length === state.open.length ? state.open : open,
  }
}

function declaresField(dependencies: readonly Dependency[], field: FieldId): boolean {
  if (!isInfraFieldId(field)) return true
  const { dependency, question } = infraField(field)
  const dep = dependencies.find((d) => d.id === dependency)
  return dep !== undefined && (question === undefined || dep.modes.some((m) => m.questions.some((q) => q.id === question)))
}

function loadedAnswers(report: LoadReport): Answers {
  const answers = emptyAnswers()
  // The server read the file against its own chart (ADR 0048), so that chart is the target and fixes the role choice.
  answers.target.chart = report.chart
  if (report.chartVersionFrom === VersionSource.Header) {
    answers.target.chartVersion = report.chartVersion
  }
  return { ...answers, values: seedAnswers(answers.values, report, { skipDerived: true }) }
}

/**
 * Adds the foundation and question answers a report derives to values, as the server seeds an opened profile (ADR 0032,
 * 0044).
 * A given answer wins; values is returned unchanged when nothing is added, so the saved profile does not go stale.
 * `skipDerived` leaves out the answers the server flagged as equal to their derived default, which it judged
 * against the file's own answers only.
 */
function seedAnswers(values: Answers['values'], report: LoadReport, { skipDerived = false } = {}): Answers['values'] {
  const seeded = { ...values }
  let added = false
  for (const a of report.answers) {
    if (seeds(a) && !(a.id in seeded) && !(skipDerived && a.derived)) {
      seeded[a.id] = a.value
      added = true
    }
  }
  return added ? seeded : values
}

// Only a question takes a number; a foundation answer is a string or a bool.
function seeds(a: LoadReport['answers'][number]): boolean {
  return a.stage === StageId.Configuration || (a.stage === StageId.Foundations && typeof a.value !== 'number')
}

/** Takes the report of the same file read under another root and seeds the foundation answers it now derives. */
function rootChanged(state: AppState, report: LoadReport, file: File): AppState {
  // A late answer for a file that has since been replaced or dropped is stale.
  if (state.loadedFile !== file) {
    return { ...state, rereading: false }
  }
  // The flag was judged against the file's answers, not the session's, so every entry not given yet is seeded.
  const values = seedAnswers(state.answers.values, report)
  const answers = values === state.answers.values ? state.answers : { ...state.answers, values }
  return { ...state, rereading: false, loaded: report, answers }
}

// A question's field sits on its feature's page, so that page is shown.
function focusField(state: AppState, field: FocusId): AppState {
  const next = { ...goTo(state, fieldStage(field, state.questions)), focus: field }
  const feature = isAnswerFieldId(field) ? questionFeature(state.questions, answerId(field)) : undefined
  return feature ? { ...next, configurationPage: feature.feature } : next
}

/** Pure transition function of the store. */
export function reducer(state: AppState, action: Action): AppState {
  switch (action.type) {
    case 'newConfiguration':
      return startOver(state, FIRST_STAGE, emptyAnswers())
    case 'fileLoaded':
      return startOver(state, StageId.Review, loadedAnswers(action.report), action.report, action.file)
    case 'profileOpened':
      return profileOpened(state, action)
    case 'valuesGenerated':
      return valuesGenerated(state, action)
    case 'trialStarted':
      return trialStarted(state, action.trial)
    case 'profileSaved':
      return {
        ...state,
        profilePath: action.path,
        profileModel: action.profile.model,
        profileCatalogue: action.profile.catalogue,
        profileNotes: action.notes,
      }
    case 'roleApplied':
      return roleApplied(state, action)
    case 'featuresChanged':
      // A new answers object is what makes the saved profile stale, as with every other edit.
      return withoutHiddenDetected({ ...state, answers: { ...state.answers, features: action.features } })
    case 'setAnswer': {
      const values = dropMismatched(setAnswer(state.answers.values, action.id, action.value), action.id, state.foundations, reservedRefs(state.answers.target))
      // A check ran for one address only; a changed address has not been checked.
      const stale = action.id === TIR_ADDRESS_ID && state.tirCheck?.address !== action.value
      return { ...state, answers: { ...state.answers, values }, tirCheck: stale ? undefined : state.tirCheck }
    }
    case 'tirChecked':
      return { ...state, tirCheck: action.check }
    case 'foundationsLoaded':
      return foundationsLoaded(state, action.foundations, action.questions)
    case 'pagesLoaded':
      return { ...state, pages: action.pages, serviceHosts: action.serviceHosts, pagesError: undefined }
    case 'pagesFailed':
      return { ...state, pagesError: action.message }
    case 'showPage':
      return { ...goTo(state, StageId.Configuration), configurationPage: action.feature }
    case 'infrastructureLoaded':
      return infrastructureLoaded(state, action.dependencies)
    // Another version's list would count the wrong questions; the answers stay until a list is loaded.
    case 'infrastructureFailed':
      return state.dependencies === undefined ? state : { ...state, dependencies: undefined }
    case 'rolesLoaded':
      return { ...state, rolePresets: action.presets }
    case 'setInfraMode': {
      const infrastructure = setInfraMode(state.answers.infrastructure, action.dependency, action.mode)
      return { ...state, answers: { ...state.answers, infrastructure } }
    }
    case 'setInfraAnswer': {
      const infrastructure = setInfraAnswer(state.answers.infrastructure, action.dependency, action.question, action.value)
      return { ...state, answers: { ...state.answers, infrastructure } }
    }
    case 'scanStarted': {
      const scan: ScanState = { key: action.key, id: action.id, status: ScanStatus.Scanning, progress: [] }
      return { ...state, session: { ...state.session, [action.slot ?? ScanSlot.Scan]: scan } }
    }
    case 'scanProbe':
      return withScan(state, action.slot ?? ScanSlot.Scan, action.id, (scan) => ({ ...scan, progress: [...scan.progress, { probe: action.probe, status: action.status }] }))
    case 'scanFinished':
      return withScan(state, action.slot ?? ScanSlot.Scan, action.id, (scan) => ({
        ...scan,
        status: action.result.reachable ? ScanStatus.Done : ScanStatus.Unreachable,
        result: action.result,
      }))
    case 'scanFailed':
      return withScan(state, action.slot ?? ScanSlot.Scan, action.id, (scan) => ({ ...scan, status: ScanStatus.Failed, error: action.error }))
    case 'scanAborted': {
      // An unfinished scan is forgotten, so the next Stage 4 visit scans again.
      const slot = action.slot ?? ScanSlot.Scan
      const scan = state.session[slot]
      return scan?.id === action.id && scan.status === ScanStatus.Scanning ? withoutScan(state, slot) : state
    }
    case 'setReconfigure':
      return setReconfigure(state, action.confirmed)
    case 'applyDetection':
      return withInfrastructure(state, applyDetection(state.answers.infrastructure, state.dependencies, action.suggestions, action.hidden))
    case 'rootRereadStarted':
      return { ...state, rereading: true }
    case 'rootChanged':
      // The same file under another root: not a new configuration, so stage, visits, answers and session stay.
      return rootChanged(state, action.report, action.file)
    case 'rootRereadFailed':
      return { ...state, rereading: false }
    case 'goTo':
      return goTo(state, action.stage)
    case 'focusField':
      return focusField(state, action.field)
    case 'focusDone':
      return { ...state, focus: undefined }
    case 'overridesChanged':
      return { ...state, overridesRevision: state.overridesRevision + 1 }
    case 'toggleOpen':
      // The value stays either way: marking makes it provisional, unmarking keeps it.
      return { ...state, open: toggle(state.open, action.field) }
    case 'openExpert':
      return { ...state, expert: true, expertFocus: action.focus }
    case 'expertFocusDone':
      return { ...state, expertFocus: undefined }
    case 'setTarget':
      return setTarget(state, action.target)
    case 'setSession':
      return setSession(state, action.session)
  }
}

