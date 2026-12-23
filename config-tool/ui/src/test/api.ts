/** Fakes the dsc-config API for component tests by stubbing the global fetch. */
import { vi } from 'vitest'
import type { LoadReport } from '../api/load'
import { answerValues, type FeatureState, type Profile, type ProfileResponse, type RecentProfiles } from '../api/profile'
import type { FeatureChoice, FeaturesResult, FeatureToggle } from '../api/features'
import type { Foundation, FoundationList, ResourceTable } from '../api/foundations'
import type { ImportPreview, ImportResult, TIRCheckResult } from '../api/dataspace'
import type { Dependency, InfraQuestion, InfrastructureList, QuestionComponent } from '../api/infrastructure'
import { PinKind, type AnswerDiff, type AnswerLabel, type Change, type ChangeGroup, type Finding, type Leaf, type Pin, type RenderResult } from '../api/render'
import { recommends, type Feature, type Offer, type PresetResult, type RoleCatalogue, type RoleChange } from '../api/roles'
import type { Kubeconfig, ModelInfo } from '../api/target'
import type { Trial, TrialWritten } from '../api/trial'
import type { ClusterResult, ProbeResult, ScanReason, ScanResult } from '../api/scan'
import { Reason, type InstallSpec, type Prerequisite } from '../api/prerequisites'
import type { Ownership } from '../api/ownership'
import type { ProgressEvent } from '../api/client'
import type { AdvancedResult } from '../api/advanced'
import type { ExpertSave, ExpertText, ValidateResult } from '../api/expert'
import type { OverrideList } from '../api/overrides'
import type { ValidationResult } from '../api/validate'
import type { GenerateResult } from '../api/generate'
import { PageStatus, type FeatureQuestions, type Page, type PagesResult, type QuestionList } from '../api/configuration'
import { currentPage, needsConfiguration } from '../state/configuration'
import { StageId } from '../state/stageIds'

/** The model the real 10.16.0 bundle produces. */
export const MODEL: ModelInfo = {
  charts: [
    {
      name: 'data-space-connector',
      versions: [
        { version: '10.16.0', latest: true },
        { version: '10.15.0', latest: false },
      ],
    },
  ],
}

/** The status the contexts route answers for a kubeconfig it cannot read. */
export const HTTP_NOT_FOUND = 404

/** A kubeconfig answer, or a status code the route fails with. */
export type ContextsAnswer = Kubeconfig | number

/** The KUBECONFIG file refusedKubeconfig names when the field is empty. */
export const DEFAULT_RULES_FILE = '/dev/fd/63'

/** The server's message for a kubeconfig it refused; the default rules name the file they read. */
export function refusedKubeconfig(path: string): string {
  return `cannot read kubeconfig: ${path || DEFAULT_RULES_FILE} is not a regular file`
}

/** A load report that fills every list, has both answer origins and one underived marker id. */
export const REPORT: LoadReport = {
  source: 'provider.yaml',
  chart: 'data-space-connector',
  chartVersion: '10.16.0',
  chartVersionFrom: 'header',
  root: '',
  rootFrom: 'detected',
  rootCandidates: [''],
  generated: true,
  sha256: 'a'.repeat(64),
  counts: { owned: 1, recognized: 1, unknown: 2, skipped: 1, total: 5 },
  owned: [{ path: 'did.enabled', line: 5, value: 'true', answer: 'identity.did.enabled' }],
  recognized: [{ path: 'scorpio.enabled', line: 9, value: 'false', answer: 'data.scorpio.enabled' }],
  unknown: [
    { path: 'keycloak.ingress.host', line: 12, value: 'kc.example.org' },
    { path: 'marketplace.replicas', line: 20, value: '2', note: 'differs from market.replicas = 1' },
  ],
  skipped: [{ path: 'mongodb.enabled', line: 30, value: 'false', note: 'shadowed by line 31' }],
  answers: [
    { id: 'identity.did.enabled', stage: 'features', value: true, paths: ['did.enabled'], from: 'owned' },
    { id: 'domain.base', stage: 'foundations', value: 'example.org', paths: ['keycloak.ingress.host'], from: 'recognized' },
  ],
  markers: [{ path: 'did', line: 4, answerIds: ['identity.did.enabled', 'did.value'], underived: ['did.value'] }],
}

/** A load report, or a status code the route fails with. */
export type LoadAnswer = LoadReport | number

/** The server's message for an upload it refused. */
export function refusedUpload(name: string, status: number): string {
  return `cannot load ${name}: refused with ${status}`
}

/** A load that answers only when `resolve` is called. */
export function lateLoad() {
  let resolve: (report: LoadReport) => void = () => {}
  const pending = new Promise<LoadReport>((done) => (resolve = done))
  return { load: () => pending, resolve }
}

/** Where the fake recent list puts a new profile. */
export const DEFAULT_DIR = '/home/user/dsc'

/** The body PUT /api/profile receives. */
export interface SaveBody {
  path: string
  overwrite: boolean
  profile: Profile
  sourceSha256?: string
}

/** An answer of a profile route, or a status code it fails with. */
export type ProfileAnswer<T> = T | number

/** The profile routes' fakes; by default the list is empty, save echoes and open finds nothing. */
export interface ProfileFakes {
  /** GET /api/profile/recent; `params` carries the optional `releaseName`. */
  recent?: (params: URLSearchParams) => ProfileAnswer<RecentProfiles> | Promise<ProfileAnswer<RecentProfiles>>
  save?: (body: SaveBody) => ProfileAnswer<ProfileResponse>
  open?: (path: string) => ProfileAnswer<ProfileResponse> | Promise<ProfileAnswer<ProfileResponse>>
}

/** The server's message for a refused profile request. */
export function refusedProfile(path: string, status: number): string {
  return `${path}: refused with ${status}`
}

const PROFILE_DEFAULTS: Required<ProfileFakes> = {
  recent: (params) => ({ entries: [], defaultDir: DEFAULT_DIR, defaultName: `${params.get('releaseName') || 'connector'}.dscprofile.yaml`, notes: [] }),
  save: (body) => ({ path: body.path, profile: body.profile, notes: [] }),
  open: () => HTTP_NOT_FOUND,
}

const TRUST_ANCHOR = 'trust-anchor'
const DSC_CHART = 'data-space-connector'
const TRUST_ANCHOR_VERSION = '1.3.6'
const DSC_VERSION = '10.16.0'

/** A trial matching config-tool/trial/trial.yaml: three releases in install order, one warning with a link. */
export const TRIAL: Trial = {
  profile: 'local-trial',
  environment: 'development',
  releases: [TRUST_ANCHOR, 'provider', 'consumer'].map((role) => {
    const trustAnchor = role === TRUST_ANCHOR
    return {
      role,
      releaseName: role,
      namespace: role,
      chart: trustAnchor ? TRUST_ANCHOR : DSC_CHART,
      chartVersion: trustAnchor ? TRUST_ANCHOR_VERSION : DSC_VERSION,
      source: `k3s/${role}.yaml`,
      file: `${role}.yaml`,
      values: `# ${role}\n`,
    }
  }),
  warnings: [
    { id: 'self-signed', releases: ['provider', 'consumer'], message: 'Certificates are self-signed.' },
    { id: 'memory', releases: [TRUST_ANCHOR, 'provider', 'consumer'], message: 'Sized for a laptop.', link: 'https://example.org/sizing' },
  ],
}

/** An answer of a trial route, or a status code it fails with. */
export type TrialAnswer<T> = T | number

/** The trial routes' fakes; by default GET answers TRIAL and write puts the three files into `dir`. */
export interface TrialFakes {
  fetch?: () => TrialAnswer<Trial> | Promise<TrialAnswer<Trial>>
  write?: (dir: string) => TrialAnswer<TrialWritten>
}

/** The server's message for a refused trial request. */
export function refusedTrial(status: number): string {
  return `trial refused with ${status}`
}

const TRIAL_DEFAULTS: Required<TrialFakes> = {
  fetch: () => TRIAL,
  write: (dir) => ({ dir, files: TRIAL.releases.map((release) => `${dir}/${release.file}`) }),
}

/** Offers of one fake role for its recommended, its available, its required and the remaining catalogue features. */
function offers(recommended: string[], available: string[], required: string[] = []): Record<string, Offer> {
  const offer = (id: string): Offer =>
    required.includes(id) ? 'required' : recommended.includes(id) ? 'recommended' : available.includes(id) ? 'available' : 'not-offered'
  return Object.fromEntries(ROLE_FEATURES.map((id) => [id, offer(id)]))
}

const ROLE_FEATURES = ['identity.issuer', 'data.scorpio', 'obs.tracing', 'ta.registry']
const DSC_FEATURES = ROLE_FEATURES.filter((id) => id !== 'ta.registry')

/** The catalogue fields a fake feature leaves at their empty value. */
export const FEATURE_DEFAULTS: Omit<Feature, 'id' | 'title' | 'summary' | 'group'> = {
  consequence: '', chart: DSC_CHART, keys: [], renders: [], needs: [], docs: '', questions: 0,
}

/** A role catalogue shaped like the real 10.16.0 one, cut down to four features. */
export const ROLES: RoleCatalogue = {
  roles: [
    { id: 'consumer', title: 'Consumer', summary: 'Consumes data.', chart: DSC_CHART, docs: 'roles#consumer',
      floor: { memory: '0.8Gi', cpu: '50m', measuredWith: '10.13.2' }, features: offers(['identity.issuer'], ['obs.tracing']) },
    { id: 'provider', title: 'Provider', summary: 'Offers data.', chart: DSC_CHART, docs: 'roles#provider',
      floor: { memory: '2.3Gi', cpu: '200m', measuredWith: '10.13.2' }, features: offers(['identity.issuer', 'data.scorpio'], ['obs.tracing']) },
    { id: 'consumer-provider', title: 'Consumer + Provider', summary: 'Both.', chart: DSC_CHART, docs: 'roles#consumer-provider',
      floor: { memory: '2.3Gi', cpu: '200m', measuredWith: '10.13.2' }, features: offers(['data.scorpio'], ['obs.tracing'], ['identity.issuer']) },
    { id: 'operator', title: 'Operator', summary: 'Runs the trust anchor.', chart: TRUST_ANCHOR, docs: 'roles#operator',
      floor: { memory: '0.3Gi', cpu: '20m', measuredWith: '1.3.0' }, features: offers([], [], ['ta.registry']) },
    { id: 'custom', title: 'Custom', summary: 'Pick every feature.', chart: DSC_CHART, docs: 'roles#custom', floor: null,
      features: offers([], DSC_FEATURES) },
  ],
  features: [
    { ...FEATURE_DEFAULTS, id: 'identity.issuer', title: 'Credential issuer', summary: 'Issue credentials to your users.', group: 'identity',
      consequence: 'Participants cannot get credentials from you.', keys: ['keycloak'], needs: ['postgres'],
      docs: 'doc/deployment-integration/roles/README.md#credential-issuer',
      renders: [{ path: 'keycloak.enabled', value: true, whenDisabled: 'render', off: false }] },
    { ...FEATURE_DEFAULTS, id: 'data.scorpio', title: 'Context broker', summary: 'Serve NGSI-LD data to participants.', group: 'data', keys: ['scorpio'],
      needs: ['postgres'], renders: [{ path: 'scorpio.enabled', value: true, whenDisabled: 'render', off: false }] },
    { ...FEATURE_DEFAULTS, id: 'obs.tracing', title: 'Tracing', summary: 'Send traces to an OTLP endpoint.', group: 'observability', keys: ['tracing'],
      renders: [{ path: 'tracing.enabled', value: true, whenDisabled: 'omit', off: null }] },
    { ...FEATURE_DEFAULTS, id: 'ta.registry', title: 'Trusted issuers registry', summary: 'The trust anchor.', group: 'operator',
      chart: TRUST_ANCHOR, keys: ['trusted-issuers-list'] },
  ],
  groups: ['identity', 'access', 'data', 'contracts', 'marketplace', 'interop', 'consent', 'operator', 'observability'],
}

/** The ROLES catalogue feature with `id`; throws for an unknown one. */
export function catalogueFeature(id: string): Feature {
  const found = ROLES.features.find((f) => f.id === id)
  if (!found) throw new Error(`no feature ${id}`)
  return found
}

/** The body POST /api/preset receives. */
export interface PresetBody {
  profile: Profile
  role: string
  sourceSha256?: string
}

/** The body POST /api/features receives. */
export interface FeaturesBody {
  profile: Profile
  sourceSha256?: string
  toggle: FeatureToggle | null
}

/** An answer of a role route, or a status code it fails with. */
export type RoleAnswer<T> = T | number

/** The role routes' fakes; by default GET answers ROLES, preset applies the role without features or switch and
 *  features answers `featureChoices` after recording the toggle as source user. */
export interface RoleFakes {
  roles?: (chart: string, version: string) => RoleAnswer<RoleCatalogue> | Promise<RoleAnswer<RoleCatalogue>>
  preset?: (body: PresetBody) => RoleAnswer<PresetResult>
  features?: (body: FeaturesBody) => RoleAnswer<FeaturesResult> | Promise<RoleAnswer<FeaturesResult>>
}

/** The choices the server derives from a profile with a ROLES role: every feature of the role's chart, in bundle order. */
export function featureChoices(profile: Profile): FeatureChoice[] {
  const role = ROLES.roles.find((r) => r.id === profile.role)
  if (!role) return []
  const inChart = (id: string) => (id === 'ta.registry') === (role.chart === TRUST_ANCHOR)
  return ROLES.features
    .filter((f) => inChart(f.id))
    .map((f) => {
      const offer = role.features[f.id] ?? 'not-offered'
      const preset = recommends(offer)
      const state = profile.features?.[f.id] ?? { enabled: false, source: 'preset' as const }
      return { id: f.id, offer, preset, ...state, deliberate: state.enabled !== preset && state.source !== 'preset', needs: [] }
    })
}

/** POST /api/features as the server answers it: the toggle recorded as source user, then the choices. */
export function recordToggle(body: FeaturesBody): FeaturesResult {
  const { profile, toggle } = body
  const features = toggle ? { ...profile.features, [toggle.feature]: { enabled: toggle.enabled, source: 'user' as const } } : profile.features
  const next = { ...profile, features }
  return { profile: next, choices: featureChoices(next), resolution: toggle ? { changes: [], consent: [], needsConsent: false } : null }
}

/** A feature's state as the server reads it: recorded, else the preset of the profile's ROLES role. */
function effectiveState(profile: Profile, id: string): FeatureState {
  const role = ROLES.roles.find((r) => r.id === profile.role)
  return profile.features?.[id] ?? { enabled: role !== undefined && recommends(role.features[id] ?? 'not-offered'), source: 'preset' }
}

/** The RoleChange the server reports for `before` -> `after`, both with a ROLES role; null when `before` has none. */
export function roleChange(before: Profile, after: Profile): RoleChange | null {
  if (!before.role) return null
  const ids = new Set(
    [before, after].flatMap((p) => [...Object.keys(ROLES.roles.find((r) => r.id === p.role)?.features ?? {}), ...Object.keys(p.features ?? {})]),
  )
  const known = ROLES.features.map((f) => f.id)
  const ordered = [...known.filter((id) => ids.has(id)), ...[...ids].filter((id) => !known.includes(id)).sort()]
  const change: RoleChange = { fromRole: before.role, toRole: after.role ?? '', enabled: [], disabled: [], kept: [], resolved: [] }
  for (const id of ordered) {
    const was = effectiveState(before, id)
    const now = effectiveState(after, id)
    if (now.source !== 'preset' && now.enabled === was.enabled) change.kept.push({ id, enabled: now.enabled, source: now.source })
    else if (now.enabled && !was.enabled) change.enabled.push(id)
    else if (!now.enabled && was.enabled) change.disabled.push(id)
  }
  return change
}

/** The server's message for a refused role request. */
export function refusedRole(status: number): string {
  return `role request refused with ${status}`
}

const ROLE_DEFAULTS: Required<RoleFakes> = {
  roles: () => ROLES,
  preset: (body) => {
    const profile = { ...body.profile, role: body.role, features: {} }
    return { profile, chartSwitch: null, change: roleChange(body.profile, profile) }
  },
  features: recordToggle,
}

/** A cut of the 10.16.0 foundations: two answers the user gives and one host derived from the domain. */
export const FOUNDATIONS: FoundationList = {
  foundations: [
    {
      id: 'org.displayName',
      stage: 'foundations',
      type: 'string',
      group: 'organization',
      default: '',
      defaultWhen: null,
      prefix: '',
      options: [],
      label: 'Display name',
      help: 'The organization name other participants see.',
      doc: 'doc/deployment-integration/roles/KEYCLOAK.md',
      targets: [{ path: 'keycloak.realm.displayNameHtml', component: 'keycloak' }],
      count: 1,
      components: ['keycloak'],
      features: [],
    },
    {
      id: 'domain.base',
      stage: 'foundations',
      type: 'domain',
      group: 'network',
      default: '',
      defaultWhen: null,
      prefix: '',
      options: [],
      label: 'Base domain',
      help: 'Every public host name is derived from it.',
      doc: 'doc/deployment-integration/roles/PREREQUISITES.md#public-names-have-to-resolve-inside-the-cluster',
      targets: [
        { path: 'decentralizedIam.odrlAuthorization.apisix.ingress.tls[0].secretName', component: 'decentralizedIam' },
        { path: 'keycloak.ingress.hosts[0].host', component: 'keycloak' },
        { path: 'keycloak.realm.frontendUrl', component: 'keycloak' },
      ],
      count: 3,
      components: ['decentralizedIam', 'keycloak'],
      features: [],
    },
    {
      id: 'host.keycloak',
      stage: 'foundations',
      type: 'hostname',
      group: 'network',
      default: 'keycloak.{{ .domain.base }}',
      defaultWhen: null,
      prefix: '',
      options: [],
      label: 'Keycloak host',
      help: 'Keycloak, the credential issuer.',
      doc: 'doc/deployment-integration/roles/KEYCLOAK.md#ingress-and-tls',
      targets: [
        { path: 'keycloak.ingress.hosts[0].host', component: 'keycloak' },
        { path: 'keycloak.realm.frontendUrl', component: 'keycloak' },
      ],
      count: 2,
      components: ['keycloak'],
      features: ['identity.issuer'],
    },
  ],
  resources: null,
}

/** The DID pair of the 10.16.0 bundle: a method choice and a DID derived from the domain only while it is did:web. */
export const DID_METHOD: Foundation = {
  id: 'did.method',
  stage: 'foundations',
  type: 'choice',
  group: 'organization',
  default: 'did:web',
  defaultWhen: null,
  prefix: '',
  options: [
    { value: 'did:web', label: 'did:web', note: 'Resolved over HTTPS from the base domain.' },
    { value: 'did:key', label: 'did:key', note: 'Meant for local development.' },
  ],
  label: 'DID method',
  help: 'How other participants resolve the DID.',
  doc: 'doc/deployment-integration/roles/provider/README.md#did-and-key-management',
  targets: [],
  count: 0,
  components: [],
  features: [],
}

export const DID_VALUE: Foundation = {
  id: 'did.value',
  stage: 'foundations',
  type: 'did',
  group: 'organization',
  default: 'did:web:{{ .domain.base }}',
  defaultWhen: { id: 'did.method', equals: 'did:web' },
  prefix: '{{ .did.method }}:',
  options: [],
  label: 'Organization DID',
  help: 'The identity other participants know the organization by.',
  doc: 'doc/deployment-integration/roles/provider/README.md#did-and-key-management',
  targets: [
    { path: 'contract-management.did', component: 'contract-management' },
    { path: 'fdsc-edc.common.config.edc.participant.id', component: 'fdsc-edc' },
    { path: 'keycloak.issuerDid', component: 'keycloak' },
  ],
  count: 3,
  components: ['contract-management', 'fdsc-edc', 'keycloak'],
  features: [],
}

/** FOUNDATIONS with the DID pair after the base domain, as the bundle declares them. */
export const DID_FOUNDATIONS: FoundationList = {
  ...FOUNDATIONS,
  foundations: [...FOUNDATIONS.foundations.slice(0, 2), DID_METHOD, DID_VALUE, ...FOUNDATIONS.foundations.slice(2)],
}

/** The resource profile of the 10.16.0 bundle, derived from Stage 1's environment. */
export const RESOURCE_PROFILE: Foundation = {
  id: 'resources.profile',
  stage: 'foundations',
  type: 'choice',
  group: 'platform',
  default: '{{ .target.environment }}',
  defaultWhen: null,
  prefix: '',
  options: [
    { value: 'development', label: 'Development', note: 'Small requests that fit a single node.' },
    { value: 'production', label: 'Production', note: 'Memory request equal to the limit.' },
    { value: 'custom', label: 'Custom', note: "Leaves the chart's defaults; you size the components yourself." },
  ],
  label: 'Resource profile',
  help: 'The CPU and memory requests and limits of the Java components.',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#set-memory-limits-on-the-java-components',
  targets: [
    { path: 'keycloak.resources.limits.cpu', component: 'keycloak' },
    { path: 'scorpio.resources.limits.cpu', component: 'scorpio' },
  ],
  count: 2,
  components: ['keycloak', 'scorpio'],
  features: [],
}

/** A two-component cut of the 10.16.0 resources table. */
export const RESOURCES: ResourceTable = {
  answer: RESOURCE_PROFILE.id,
  measuredOn: '10.13.2',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#sizing',
  components: [
    { id: 'keycloak', label: 'Keycloak', path: 'keycloak.resources' },
    { id: 'scorpio', label: 'Scorpio', path: 'scorpio.resources' },
  ],
  profiles: {
    development: {
      keycloak: { requests: { cpu: '100m', memory: '768Mi' }, limits: { cpu: '1', memory: '2Gi' } },
      scorpio: { requests: { cpu: '100m', memory: '512Mi' }, limits: { cpu: '1500m', memory: '1Gi' } },
    },
    production: {
      keycloak: { requests: { cpu: '500m', memory: '2Gi' }, limits: { cpu: '2', memory: '2Gi' } },
      scorpio: { requests: { cpu: '250m', memory: '1Gi' }, limits: { cpu: '2', memory: '1Gi' } },
    },
  },
}

/** FOUNDATIONS with the platform group last and its resources table, as the bundle declares them. */
export const PLATFORM_FOUNDATIONS: FoundationList = {
  foundations: [...FOUNDATIONS.foundations, RESOURCE_PROFILE],
  resources: RESOURCES,
}

const egressFoundation = (f: Pick<Foundation, 'id' | 'type' | 'label' | 'default' | 'defaultWhen'>): Foundation => ({
  stage: 'foundations',
  group: 'egress',
  prefix: '',
  options: [],
  help: '',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#outbound-access',
  targets: [{ path: 'keycloak.proxy.noProxy', component: 'keycloak' }],
  count: 1,
  components: ['keycloak'],
  features: [],
  ...f,
})

/** The egress group of the 10.16.0 bundle: proxy.https switches the other two proxy answers (ADR 0035). */
export const EGRESS: Foundation[] = [
  egressFoundation({ id: 'proxy.https', type: 'url', label: 'HTTPS proxy', default: '', defaultWhen: null }),
  egressFoundation({ id: 'proxy.http', type: 'url', label: 'HTTP proxy', default: '{{ .proxy.https }}', defaultWhen: { id: 'proxy.https', equals: '', set: true } }),
  egressFoundation({
    id: 'proxy.no',
    type: 'string',
    label: 'No proxy',
    default: 'localhost,{{ .target.namespace }}.svc,{{ fullname .target.release "keycloak" }}',
    defaultWhen: { id: 'proxy.https', equals: '', set: true },
  }),
  egressFoundation({ id: 'ca.privateSecret', type: 'secretName', label: 'Private CA Secret', default: '', defaultWhen: null }),
]

/** FOUNDATIONS with the egress group last, as the bundle declares it. */
export const EGRESS_FOUNDATIONS: FoundationList = { foundations: [...FOUNDATIONS.foundations, ...EGRESS], resources: null }

/** The body POST /api/render receives. */
export interface RenderBody {
  profile: Profile
  sourceSha256?: string
  profilePath?: string
  scan?: ClusterResult
  reconfigure?: boolean
}

/** An answer of a foundations route, or a status code it fails with. */
export type FoundationAnswer<T> = T | number

/** The foundation routes' fakes; by default GET answers FOUNDATIONS and render answers `renderLeaves` diffed against
 *  the previous render of the same mockApi. */
export interface FoundationFakes {
  foundations?: (chart: string, version: string) => FoundationAnswer<FoundationList>
  render?: (body: RenderBody) => FoundationAnswer<RenderResult> | Promise<FoundationAnswer<RenderResult>>
  questions?: (chart: string, version: string) => FoundationAnswer<QuestionList>
  pages?: (body: PagesBody) => FoundationAnswer<PagesResult>
  advanced?: (body: AdvancedBody) => FoundationAnswer<AdvancedResult>
  /** GET /api/overrides: the session layer's listing; a promise holds the answer back. */
  listOverrides?: () => FoundationAnswer<OverrideList> | Promise<FoundationAnswer<OverrideList>>
  /** POST and DELETE /api/overrides; a refusal is the 422 body `{path, reason, message}`. */
  setOverride?: (body: OverrideBody) => FoundationAnswer<OverrideList> | Refused
  removeOverride?: (path: string) => FoundationAnswer<OverrideList>
  /** POST /api/expert: the composed file the editor opens. */
  expert?: (body: PagesBody) => FoundationAnswer<ExpertText>
  /** PUT /api/expert; a 409 or 422 is a Refused. */
  saveExpert?: (body: ExpertSaveBody) => FoundationAnswer<ExpertSave> | Refused
  /** POST /api/validate with the posted text and its query. */
  validate?: (text: string, params: URLSearchParams) => FoundationAnswer<ValidateResult>
  /** POST /api/validate/layers; a promise holds the answer back. */
  validateLayers?: (body: RenderBody) => FoundationAnswer<ValidationResult> | Promise<FoundationAnswer<ValidationResult>>
  /** POST /api/generate; by default it writes the bundle `bundleWritten` describes. */
  generate?: (body: GenerateBody) => FoundationAnswer<GenerateResult> | Refused | Promise<FoundationAnswer<GenerateResult>>
}

/** The body POST /api/generate receives. */
export interface GenerateBody extends RenderBody {
  dir: string
  overwrite?: boolean
}

/** A bundle write of BUNDLE_NAMES into `body.dir`, every file created; the profile written is the one sent. */
export function bundleWritten(body: GenerateBody): GenerateResult {
  const at = (name: string) => `${body.dir}/${name}`
  return {
    path: at(BUNDLE_NAMES.values),
    retired: [],
    findings: [],
    profileUpdated: true,
    sourceSha256: 'b'.repeat(64),
    profile: { ...body.profile, source: { file: BUNDLE_NAMES.values, root: '', sha256: 'b'.repeat(64) } },
    files: [
      { kind: 'nextSteps', path: at(BUNDLE_NAMES.nextSteps), action: 'created' },
      { kind: 'values', path: at(BUNDLE_NAMES.values), action: 'created' },
      { kind: 'profile', path: at(BUNDLE_NAMES.profile), action: 'created' },
    ],
    profilePath: at(BUNDLE_NAMES.profile),
  }
}

/** A gate run where every layer ran and nothing was found. */
export const VALIDATION_PASSED: ValidationResult = {
  findings: [],
  blocking: false,
  layers: [
    { layer: 'schema', ran: true },
    { layer: 'rules', ran: true },
    { layer: 'render', ran: true },
  ],
}

/** The body of PUT /api/expert. */
export interface ExpertSaveBody extends PagesBody {
  text: string
  baseSha256: string
  replaceLoaded?: boolean
}

/** The composed file POST /api/expert answers by default: an empty layer, nothing rendered. */
export const EMPTY_EXPERT: ExpertText = { text: '', sha256: 'e3b0c442', owned: [], findings: [] }

/** The body of POST /api/advanced. */
export interface AdvancedBody extends PagesBody {
  feature: string
}

/** The body of POST /api/overrides: exactly one of `value` and `yaml`. */
export interface OverrideBody extends AdvancedBody {
  path: string
  value?: unknown
  yaml?: string
  replaceLoaded?: boolean
}

/** A refused request answered with `status` and `body` as the server writes it. */
export interface Refused {
  status: number
  body: Record<string, unknown>
}

const NO_OVERRIDES: OverrideList = { overrides: [], count: 0 }

/** The body of POST /api/configuration. */
export interface PagesBody {
  profile: Profile
  sourceSha256?: string
}

/** The pages the server lists for `profile` over `features`, as `configuration.Pages` does without a load: a recorded-on
 *  feature, or one holding an answered question, in the order `features` declares them. */
export function pagesOf(profile: Profile, features: readonly FeatureQuestions[]): PagesResult {
  const values = answerValues(profile.answers)
  const pages = features
    .filter((f) => profile.features?.[f.feature]?.enabled === true || f.questions.some((q) => values[q.answerId] !== undefined))
    .map((f): Page => {
      const base: Page = { feature: f.feature, questions: f.questions.map((q) => q.answerId), answered: [], kept: [], underived: [], inherited: [], overridden: [], missing: [], status: PageStatus.Defaults }
      return currentPage(base, features, values)
    })
  return { pages, needConfiguration: pages.filter(needsConfiguration).length }
}

/** The server's message for a refused foundations request. */
export function refusedFoundations(status: number): string {
  return `foundations request refused with ${status}`
}

const leaf = (path: string, value: unknown, foundation: string, fn: string): Leaf => ({
  path,
  value,
  provenance: { foundation, answers: [foundation], fn, target: 0, pinned: false, kept: false },
})

/** The leaves the FOUNDATIONS cut renders from `profile`'s answers, sorted by path. */
export function renderLeaves(profile: Profile): Leaf[] {
  const answers = profile.answers ?? {}
  const leaves: Leaf[] = []
  const given = answers['host.keycloak']
  const host = typeof given === 'string' ? given : typeof answers['domain.base'] === 'string' ? `keycloak.${answers['domain.base']}` : undefined
  if (host !== undefined) {
    leaves.push(leaf('keycloak.ingress.hosts[0].host', host, 'host.keycloak', 'copy'), leaf('keycloak.realm.frontendUrl', `https://${host}`, 'host.keycloak', 'tpl'))
  }
  if (typeof answers['org.displayName'] === 'string') {
    leaves.push(leaf('keycloak.realm.displayNameHtml', `<span>${answers['org.displayName']}</span>`, 'org.displayName', 'tpl'))
  }
  return leaves.sort((a, b) => a.path.localeCompare(b.path))
}

/** The foundations of FOUNDATIONS whose default derives from the domain. */
const derivedFoundations = () => FOUNDATIONS.foundations.filter((f) => f.default !== '')

/** What `f`'s default derives from `profile`'s domain; empty without one. */
function deriveOf(f: Foundation, profile: Profile): string {
  const base = profile.answers?.['domain.base']
  return typeof base === 'string' ? f.default.replace('{{ .domain.base }}', base) : ''
}

/** `id` with its FOUNDATIONS label and stage, as the server labels an answer id. */
export function labelOf(id: string): AnswerLabel {
  const f = FOUNDATIONS.foundations.find((o) => o.id === id)
  return { id, label: f?.label ?? '', stage: (f?.stage ?? StageId.Foundations) as StageId }
}

const DOMAIN_ID = 'domain.base'

/** The given answers of `profile` that FOUNDATIONS derives from the domain, as render.Pins lists the answer pins. */
export function pinsOf(profile: Profile): Pin[] {
  const answers = profile.answers ?? {}
  return derivedFoundations()
    .filter((f) => answers[f.id] !== undefined)
    .map((f) => ({
      kind: PinKind.Answer,
      id: f.id,
      value: answers[f.id],
      inherited: deriveOf(f, profile),
      sources: [labelOf(DOMAIN_ID)],
      foundation: f.id,
      label: f.label,
      stage: f.stage as StageId,
    }))
}

/** `next`'s derived answers against `prev` as render.DerivedDiff reports them; empty without a previous render. */
export function derivedOf(prev: Profile | undefined, next: Profile): AnswerDiff {
  const diff: AnswerDiff = { rederived: [], pinned: [] }
  if (!prev) return diff
  for (const f of derivedFoundations()) {
    const was = deriveOf(f, prev)
    const now = deriveOf(f, next)
    const kept = next.answers?.[f.id]
    if (kept === undefined) {
      const before = prev.answers?.[f.id] ?? (was || null)
      const after = now || null
      if (before !== after) diff.rederived.push({ ...labelOf(f.id), before, after })
    } else if (was !== now) {
      diff.pinned.push({ ...labelOf(f.id), kept, before: was, after: now })
    }
  }
  return diff
}

/** A warning on the base domain, which the FOUNDATIONS cut can show; the real rule points at `did.method`. */
export const DOMAIN_WARNING: Finding = {
  rule: 'domain-warning',
  severity: 'warning',
  layer: 'rules',
  stage: 'foundations',
  field: 'answers.domain.base',
  message: 'A domain other participants may not resolve.',
  consequence: '',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#public-names-have-to-resolve-inside-the-cluster',
}

/** The bundle names every render fake answers: an unsaved profile of release `provider`, nothing loaded. */
export const BUNDLE_NAMES: RenderResult['bundleNames'] = { values: 'values.yaml', profile: 'provider.dscprofile.yaml', nextSteps: 'NEXT_STEPS.md' }

/** The generated-file part of a render fake that loaded nothing and generates nothing. */
export const NO_VALUES: Pick<RenderResult, 'values' | 'valuesDiff' | 'owned' | 'bundleNames'> = { values: '', valuesDiff: [], owned: [], bundleNames: BUNDLE_NAMES }

/** A render fake that answers `findings` once the base domain is given, and no diff. */
export function renderWithFindings(findings: Finding[]): (body: RenderBody) => RenderResult {
  return (body) => ({
    tree: { leaves: renderLeaves(body.profile) },
    diff: { groups: [] },
    derived: { rederived: [], pinned: [] },
    pins: pinsOf(body.profile),
    findings: body.profile.answers?.['domain.base'] === undefined ? [] : findings,
    secrets: [],
    ...NO_VALUES,
  })
}

/** `next` against `prev` as render.Diff groups it, without pinning: by foundation in FOUNDATIONS order. */
export function diffLeaves(prev: readonly Leaf[], next: readonly Leaf[]): ChangeGroup[] {
  const before = new Map(prev.map((l) => [l.path, l]))
  const after = new Map(next.map((l) => [l.path, l]))
  const changes: [string, Change][] = []
  for (const l of next) {
    const was = before.get(l.path)
    if (!was) changes.push([l.provenance.foundation, { path: l.path, status: 'added', after: l.value }])
    else if (was.value !== l.value) changes.push([l.provenance.foundation, { path: l.path, status: 'changed', before: was.value, after: l.value }])
  }
  for (const l of prev) {
    if (!after.has(l.path)) changes.push([l.provenance.foundation, { path: l.path, status: 'removed', before: l.value }])
  }
  return FOUNDATIONS.foundations
    .map((f) => ({ foundation: f.id, changes: changes.filter(([id]) => id === f.id).map(([, c]) => c) }))
    .filter((g) => g.changes.length > 0)
}

function foundationDefaults(): Required<FoundationFakes> {
  let last: Leaf[] = []
  let lastProfile: Profile | undefined
  return {
    foundations: () => FOUNDATIONS,
    questions: () => ({ features: [] }),
    pages: (body) => pagesOf(body.profile, []),
    advanced: () => ({ fields: [], count: 0 }),
    listOverrides: () => NO_OVERRIDES,
    setOverride: () => NO_OVERRIDES,
    removeOverride: () => NO_OVERRIDES,
    expert: () => EMPTY_EXPERT,
    saveExpert: () => ({ ...EMPTY_EXPERT, hand: [], removed: [], rerendered: [] }),
    validate: () => ({ schemaVersion: '10.24.6', errors: [] }),
    validateLayers: () => VALIDATION_PASSED,
    generate: bundleWritten,
    render: (body) => {
      const leaves = renderLeaves(body.profile)
      const groups = diffLeaves(last, leaves)
      const derived = derivedOf(lastProfile, body.profile)
      last = leaves
      lastProfile = body.profile
      return { tree: { leaves }, diff: { groups }, derived, pins: pinsOf(body.profile), findings: [], secrets: [], ...NO_VALUES }
    },
  }
}

/** The dataspace foundations of the 10.16.0 bundle: the TIR address renders, the other two are answers only. */
export const TIR_ADDRESS: Foundation = {
  id: 'dataspace.tirAddress',
  stage: 'foundations',
  type: 'url',
  group: 'dataspace',
  default: '',
  defaultWhen: null,
  prefix: '',
  options: [],
  label: 'Trust Anchor TIR address',
  help: "The Trusted Issuers Registry of the data space's Trust Anchor.",
  doc: 'doc/deployment-integration/roles/provider/README.md#vcverifier',
  targets: [{ path: 'decentralizedIam.vcAuthentication.vcverifier.deployment.verifier.tirAddress', component: 'decentralizedIam' }],
  count: 1,
  components: ['decentralizedIam'],
  features: [],
}

export const CREDENTIAL_TYPES: Foundation = {
  ...TIR_ADDRESS,
  id: 'dataspace.credentialTypes',
  type: 'credentialTypes',
  label: 'Credential types',
  help: 'The Verifiable Credential types the data space accepts.',
  doc: 'doc/deployment-integration/roles/provider/README.md#authentication-verifiable-credential-verification',
  targets: [],
  count: 0,
  components: [],
  features: [],
}

export const AUTO_REGISTRATION: Foundation = {
  ...CREDENTIAL_TYPES,
  id: 'dataspace.autoRegistration',
  type: 'bool',
  label: 'Register at the Trust Anchor automatically',
  help: 'Whether the data space registers new participants at its Trust Anchor.',
  doc: 'doc/deployment-integration/roles/operator/README.md#participant-onboarding',
}

/** FOUNDATIONS with the dataspace group after the organization, as the bundle declares them. */
export const DATASPACE_FOUNDATIONS: FoundationList = {
  ...FOUNDATIONS,
  foundations: [...FOUNDATIONS.foundations.slice(0, 1), TIR_ADDRESS, CREDENTIAL_TYPES, AUTO_REGISTRATION, ...FOUNDATIONS.foundations.slice(1)],
}

/** The values the fake descriptor publishes, by answer id. */
export const IMPORTED: Record<string, unknown> = {
  'dataspace.tirAddress': 'https://tir.dataspace.org/',
  'dataspace.credentialTypes': [{ description: 'issued to the organization', type: 'MembershipCredential' }, { type: 'UserCredential' }],
  'dataspace.autoRegistration': true,
}

/** The descriptor path the server appends to a base URL. */
export const DESCRIPTOR_PATH = '/.well-known/data-space-configuration'

/** The preview of the fake descriptor against `profile`: every imported value its given answer does not equal. */
export function importPreview(profile: Profile): ImportPreview {
  const answers = profile.answers ?? {}
  const changes = Object.entries(IMPORTED)
    .filter(([id, value]) => JSON.stringify(answers[id]) !== JSON.stringify(value))
    .map(([id, imported]) => ({ id, imported, ...(answers[id] === undefined ? {} : { current: answers[id] }) }))
  return { changes, problems: [], known: { supported_protocols: ['dsp'] }, unused: ['contact'] } as ImportPreview
}

/** The body POST /api/dataspace/import receives. */
export interface ImportBody {
  url: string
  profile: Profile
}

/** An answer of a dataspace route, or a status code it fails with. */
export type DataspaceAnswer<T> = T | number

/** The dataspace routes' fakes; by default the TIR answers 200 and the import previews IMPORTED. */
export interface DataspaceFakes {
  check?: (url: string) => DataspaceAnswer<TIRCheckResult> | Promise<DataspaceAnswer<TIRCheckResult>>
  import?: (body: ImportBody) => DataspaceAnswer<ImportResult> | Promise<DataspaceAnswer<ImportResult>>
}

/** The server's message for a refused dataspace request. */
export function refusedDataspace(status: number): string {
  return `dataspace request refused with ${status}`
}

/** The HTTP status the fake TIR answers. */
export const TIR_STATUS = 200

const DATASPACE_DEFAULTS: Required<DataspaceFakes> = {
  check: () => ({ status: 'reachable', httpStatus: TIR_STATUS }),
  import: (body) => ({ url: `${body.url.replace(/\/$/, '')}${DESCRIPTOR_PATH}`, preview: importPreview(body.profile) }),
}

type FakeQuestion = Partial<InfraQuestion> & Pick<InfraQuestion, 'id' | 'type' | 'label'> & { default?: string }

/** A question of a fake dependency; `default` is shorthand for one ungated default, every field not given is empty. */
function infraQuestion({ default: value, ...q }: FakeQuestion): InfraQuestion {
  const defaults = value === undefined ? [] : [{ value, when: null }]
  return { help: '', doc: '', options: [], defaults, features: [], when: null, readOnly: false, ingress: null, component: null, requirement: null, ...q }
}

/** The per-ingress Secret question of the fake cert-manager's external mode, expanded for one ingress. */
function secretQuestion(ingress: string, label: string, owner: string, template: string): InfraQuestion {
  return infraQuestion({
    id: `secret.${ingress}`,
    type: 'secretName',
    label: 'TLS Secret',
    help: 'The Secret of type kubernetes.io/tls that holds the host\'s certificate and key.',
    default: template,
    ingress: { id: ingress, label, owner },
  })
}

/** cert-manager as the 10.16.0 bundle declares it, with two of its ingresses (APISIX and Keycloak). */
export const CERT_MANAGER: Dependency = {
  id: 'certManager',
  title: 'TLS certificates (cert-manager)',
  help: 'Who issues the TLS certificates of the public hosts.',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#cert-manager',
  clusterWide: true,
  features: [],
  detectAnswers: ['issuer'],
  switchNote: 'together with the ClusterIssuers the other participants issue from',
  modes: [
    {
      id: 'bundled',
      label: 'Install cert-manager with the connector',
      note: '',
      warning: 'A cluster can only have one cert-manager. Install it with the connector only if no other release or installation runs it.',
      doc: 'doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once',
      development: false,
      productionDoc: '',
      excludes: [],
      omits: [],
      elements: [],
      keys: [
        { path: 'cert-manager.enabled', component: 'cert-manager' },
        { path: 'certManagerResources.type', component: 'cert-manager' },
      ],
      questions: [
        infraQuestion({
          id: 'type',
          type: 'choice',
          label: 'Issuer',
          default: 'selfsigned',
          options: [
            { value: 'selfsigned', label: 'Self-signed CA', note: 'For testing only.' },
            { value: 'prod', label: "Let's Encrypt", note: 'Every host has to be reachable from the internet.' },
          ],
        }),
        infraQuestion({ id: 'acmeEmail', type: 'email', label: 'ACME contact', when: { question: 'type', equals: 'prod' } }),
        infraQuestion({ id: 'ingressClass', type: 'resourceName', label: 'Ingress class', when: { question: 'type', equals: 'prod' } }),
        infraQuestion({
          id: 'namespace',
          type: 'resourceName',
          label: 'Namespace',
          readOnly: true,
          default: '{{ .target.namespace }}',
          when: { question: 'type', equals: 'selfsigned' },
        }),
      ],
    },
    {
      id: 'cluster',
      label: 'Use the cert-manager already in the cluster',
      note: '',
      warning: '',
      doc: '',
      development: false,
      productionDoc: '',
      excludes: [],
      omits: [],
      elements: [],
      keys: [{ path: 'keycloak.ingress.annotations."cert-manager.io/cluster-issuer"', component: 'keycloak' }],
      questions: [infraQuestion({ id: 'issuer', type: 'resourceName', label: 'ClusterIssuer' })],
    },
    {
      id: 'external',
      label: 'I provide a TLS Secret per host',
      note: '',
      warning: '',
      doc: '',
      development: false,
      productionDoc: '',
      excludes: [],
      omits: [],
      elements: [],
      keys: [{ path: 'keycloak.ingress.tls[0].secretName', component: 'keycloak' }],
      questions: [
        secretQuestion('apisix', 'APISIX', 'domain.base', 'apisix-provider-tls'),
        secretQuestion('keycloak', 'Keycloak', 'host.keycloak', '{{ .host.keycloak }}-tls'),
      ],
    },
  ],
}

const LAYOUT_SHARED = { id: 'infra.postgres.layout', equals: 'shared' }

/** One perComponent question of the fake PostgreSQL, expanded for `component`; its features include the row's. */
function componentQuestion(component: QuestionComponent, q: FakeQuestion): InfraQuestion {
  return infraQuestion({ ...q, id: `${q.id}.${component.id}`, features: component.features, component })
}

const KEYCLOAK_ROW: QuestionComponent = { id: 'keycloak', label: 'Keycloak', note: '', features: ['identity.issuer'] }
const SCORPIO_ROW: QuestionComponent = {
  id: 'scorpio',
  label: 'Scorpio',
  note: 'Scorpio needs the PostGIS extension in its database, and a database of its own in both layouts.',
  features: ['data.scorpio'],
}

function postgisQuestion(id: string, help: string): InfraQuestion {
  return infraQuestion({
    id,
    type: 'choice',
    label: 'PostGIS',
    help,
    features: ['data.scorpio'],
    options: [
      { value: 'yes', label: 'PostGIS is installed', note: '' },
      { value: 'no', label: 'No, or not known', note: '' },
    ],
  })
}

const NO_MODE_TEXT = { note: '', warning: '', doc: '', development: false, productionDoc: '', excludes: [], omits: [], elements: [] }

/** PostgreSQL as the 10.16.0 bundle declares it, with two of its component rows (Keycloak and Scorpio). */
export const POSTGRES: Dependency = {
  id: 'postgres',
  title: 'PostgreSQL',
  help: 'The database server of the components.',
  doc: 'doc/deployment-integration/roles/PREREQUISITES.md#databases',
  clusterWide: true,
  features: [],
  detectAnswers: [],
  switchNote: '',
  modes: [
    { ...NO_MODE_TEXT, id: 'bundled', label: 'Install the PostgreSQL operator with the connector', keys: [], questions: [] },
    {
      ...NO_MODE_TEXT,
      id: 'cluster',
      label: 'Use the PostgreSQL operator already in the cluster',
      keys: [],
      questions: [postgisQuestion('clusterPostgis', "The operator's image has to ship PostGIS.")],
    },
    {
      ...NO_MODE_TEXT,
      id: 'external',
      label: 'Use an existing PostgreSQL server',
      keys: [{ path: 'keycloak.database.host', component: 'keycloak' }],
      questions: [
        infraQuestion({
          id: 'layout',
          type: 'choice',
          label: 'Layout',
          default: 'perComponent',
          options: [
            { value: 'perComponent', label: 'One database per component', note: '' },
            { value: 'shared', label: 'One shared database, with a role and a schema per component', note: '' },
          ],
        }),
        infraQuestion({ id: 'server', type: 'hostname', label: 'Server' }),
        infraQuestion({ id: 'serverPort', type: 'port', label: 'Port', default: '5432' }),
        infraQuestion({ id: 'sharedDatabase', type: 'dbName', label: 'Shared database', when: { question: 'layout', equals: 'shared' } }),
        postgisQuestion('postgis', 'Scorpio needs the PostGIS extension in its own database.'),
        ...[KEYCLOAK_ROW, SCORPIO_ROW].flatMap((row) => [
          componentQuestion(row, { id: 'host', type: 'hostname', label: 'Host', default: '{{ .infra.postgres.server }}' }),
          componentQuestion(row, { id: 'port', type: 'port', label: 'Port', default: '{{ .infra.postgres.serverPort }}' }),
        ]),
        componentQuestion(KEYCLOAK_ROW, {
          id: 'database',
          type: 'dbName',
          label: 'Database',
          defaults: [
            { value: '{{ .infra.postgres.sharedDatabase }}', when: LAYOUT_SHARED },
            { value: 'keycloakdb', when: null },
          ],
        }),
        componentQuestion(KEYCLOAK_ROW, { id: 'schema', type: 'dbName', label: 'Schema', default: 'keycloak', when: { question: 'layout', equals: 'shared' } }),
        componentQuestion(KEYCLOAK_ROW, {
          id: 'secret',
          type: 'secretName',
          label: 'Secret',
          default: '{{ .target.release }}-keycloak-postgres',
          requirement: { keys: [{ source: 'username', answer: '' }, { source: 'password', answer: '' }], purpose: "The credentials of Keycloak's role." },
        }),
        componentQuestion(SCORPIO_ROW, { id: 'database', type: 'dbName', label: 'Database', default: 'ngb' }),
        componentQuestion(SCORPIO_ROW, { id: 'user', type: 'dbName', label: 'User', default: 'ngb' }),
        componentQuestion(SCORPIO_ROW, { id: 'secret', type: 'secretName', label: 'Secret', default: '{{ .target.release }}-scorpio-postgres' }),
      ],
    },
  ],
}

/** MongoDB as the 10.16.0 bundle declares it, shown only with the local marketplace; its modes ask nothing here. */
export const MONGO: Dependency = {
  id: 'mongo',
  title: 'MongoDB',
  help: "The database server of the local marketplace's charging backend and logic proxy.",
  doc: 'doc/deployment-integration/roles/provider/LOCAL_MARKETPLACE.md#mongodb',
  clusterWide: true,
  features: ['market.local'],
  detectAnswers: [],
  switchNote: '',
  modes: [
    { ...NO_MODE_TEXT, id: 'bundled', label: 'Install the MongoDB operator with the connector', keys: [], questions: [] },
    { ...NO_MODE_TEXT, id: 'cluster', label: 'Use the MongoDB operator already in the cluster', keys: [], questions: [] },
  ],
}

const TOKEN_PURPOSE = 'IdentityHub and the EDC connector read the Vault token from it.'
const HEADERS_PURPOSE = 'Holds the authorization header the workloads send to the endpoint.'
const OTLP_HEADER_KEYS = ['OTEL_EXPORTER_OTLP_HEADERS', 'QUARKUS_OTEL_EXPORTER_OTLP_TRACES_HEADERS', 'KC_TRACING_HEADER_AUTHORIZATION']

/** Vault as the 10.16.0 bundle declares it: external asks a token Secret and its key, and omits `host.vault`. */
export const VAULT: Dependency = {
  id: 'vault',
  title: 'Secret store (HashiCorp Vault)',
  help: "Where IdentityHub and the EDC connector keep the participant's signing key.",
  doc: 'doc/deployment-integration/production/VAULT.md',
  clusterWide: false,
  features: ['dsp.edc'],
  detectAnswers: [],
  switchNote: '',
  modes: [
    { ...NO_MODE_TEXT, id: 'bundled', label: 'Deploy Vault with the connector', keys: [{ path: 'vault.enabled', component: 'vault' }], questions: [] },
    {
      ...NO_MODE_TEXT,
      id: 'external',
      label: 'Use an existing Vault',
      omits: ['host.vault'],
      keys: [{ path: 'vault.hashicorp.url', component: 'vault' }],
      questions: [
        infraQuestion({ id: 'address', type: 'url', label: 'Address' }),
        infraQuestion({
          id: 'secret',
          type: 'secretName',
          label: 'Token Secret',
          requirement: { keys: [{ source: '{{ .infra.vault.tokenKey }}', answer: 'infra.vault.tokenKey' }], purpose: TOKEN_PURPOSE },
        }),
        infraQuestion({ id: 'tokenKey', type: 'secretKey', label: 'Token key' }),
      ],
    },
  ],
}

/** The OTLP endpoint as the 10.16.0 bundle declares it; external writes into the subcharts' env lists. */
export const OTLP: Dependency = {
  id: 'otlp',
  title: 'Trace collector (OTLP)',
  help: 'Where the workloads send their traces.',
  doc: 'doc/deployment-integration/observability/README.md',
  clusterWide: false,
  features: ['obs.tracing'],
  detectAnswers: [],
  switchNote: '',
  modes: [
    { ...NO_MODE_TEXT, id: 'bundled', label: 'Deploy the OpenTelemetry Collector with the connector', keys: [], questions: [] },
    {
      ...NO_MODE_TEXT,
      id: 'external',
      label: 'Use an existing OTLP endpoint',
      keys: [
        { path: 'tracing.exporter.otlp.endpoint', component: 'tracing' },
        { path: 'scorpio.additionalEnvVars', component: 'scorpio' },
      ],
      elements: [
        { list: 'scorpio.additionalEnvVars', element: 'QUARKUS_OTEL_EXPORTER_OTLP_TRACES_ENDPOINT' },
        { list: 'scorpio.additionalEnvVars', element: 'QUARKUS_OTEL_EXPORTER_OTLP_TRACES_PROTOCOL' },
      ],
      questions: [
        infraQuestion({ id: 'endpoint', type: 'url', label: 'Endpoint' }),
        infraQuestion({
          id: 'protocol',
          type: 'choice',
          label: 'Protocol',
          default: 'grpc',
          options: [
            { value: 'grpc', label: 'gRPC', note: '' },
            { value: 'http/protobuf', label: 'HTTP (protobuf)', note: '' },
          ],
        }),
        infraQuestion({ id: 'insecure', type: 'bool', label: 'Plaintext', default: 'false' }),
        infraQuestion({
          id: 'headersSecret',
          type: 'secretName',
          label: 'Header Secret',
          requirement: { keys: OTLP_HEADER_KEYS.map((source) => ({ source, answer: '' })), purpose: HEADERS_PURPOSE },
        }),
      ],
    },
  ],
}

/** Keycloak as the 10.16.0 bundle declares it; external asks answers only and excludes the issuer with the features
 *  that require it, as the server sends them closed over `requires`. */
export const KEYCLOAK: Dependency = {
  id: 'keycloak',
  title: 'Credential issuer (Keycloak)',
  help: 'The Keycloak that issues the participant credentials.',
  doc: 'doc/deployment-integration/roles/README.md',
  clusterWide: false,
  features: ['identity.issuer'],
  detectAnswers: [],
  switchNote: '',
  modes: [
    { ...NO_MODE_TEXT, id: 'bundled', label: 'Deploy Keycloak with the connector', keys: [], questions: [] },
    {
      ...NO_MODE_TEXT,
      id: 'external',
      label: 'Use an existing Keycloak',
      excludes: ['identity.issuer', 'identity.wallets', 'identity.eidas'],
      keys: [{ path: 'keycloak.enabled', component: 'keycloak' }],
      questions: [
        infraQuestion({ id: 'url', type: 'url', label: 'Base URL' }),
        infraQuestion({ id: 'realm', type: 'realm', label: 'Realm' }),
        infraQuestion({ id: 'issuer', type: 'url', label: 'Issuer' }),
        infraQuestion({ id: 'credentialEndpoint', type: 'url', label: 'Credential endpoint' }),
        infraQuestion({ id: 'tokenEndpoint', type: 'url', label: 'Token endpoint' }),
      ],
    },
  ],
}

/** The server's message for a refused infrastructure request. */
export function refusedInfrastructure(status: number): string {
  return `infrastructure request refused with ${status}`
}

/** The dependencies GET /api/infrastructure answers by default. */
export const INFRASTRUCTURE: InfrastructureList = { dependencies: [CERT_MANAGER] }

/** The body of POST /api/prerequisites; `scan` is the `cluster.Result` part of a scan only. */
export interface PrerequisitesBody {
  profile: Profile
  scan?: { reachable: boolean; reason?: ScanReason; probes: ProbeResult[] }
}

/** The body of POST /api/ownership; `scan` is the `cluster.Result` part of a scan or lookup only. */
export interface OwnershipBody extends PrerequisitesBody {
  sourceSha256?: string
}

/** An ownership answer for a cluster without other releases: nothing refused, nothing collides, the target is free. */
export function emptyOwnership(): Ownership {
  return { otherReleases: [], refusals: {}, suggestions: {}, loadedBundled: [], collisions: [], freeTarget: null }
}

const INSTALL_DOC = 'doc/deployment-integration/roles/PREREQUISITES.md#installing-the-operators-once'

/** The bundle's `install:` blocks of the three cluster-wide dependencies. */
export const INSTALL_SPECS = {
  certManager: {
    repo: 'jetstack',
    repoURL: 'https://charts.jetstack.io',
    chart: 'cert-manager',
    version: 'v1.21.3',
    release: 'cert-manager',
    namespace: 'cert-manager',
    set: ['crds.enabled=true'],
    why: 'cert-manager owns cluster-wide CRDs and webhooks.',
    doc: INSTALL_DOC,
  },
  postgres: {
    repo: 'postgres-operator-charts',
    repoURL: 'https://opensource.zalando.com/postgres-operator/charts/postgres-operator',
    chart: 'postgres-operator',
    version: '1.15.1',
    release: 'postgres-operator',
    namespace: 'postgres-operator',
    why: 'The Postgres operator owns the cluster-wide postgresql CRD.',
    doc: INSTALL_DOC,
  },
  mongo: {
    repo: 'mongodb',
    repoURL: 'https://mongodb.github.io/helm-charts',
    chart: 'community-operator',
    version: '0.13.0',
    release: 'mongo-operator',
    namespace: 'mongo-operator',
    set: ['operator.watchNamespace="*"', 'database.namespace={{ .target.namespace }}'],
    why: 'The MongoDB operator owns the cluster-wide MongoDBCommunity CRD.',
    doc: INSTALL_DOC,
  },
} satisfies Record<string, InstallSpec>

/** `model.InstallSpec.Commands`: the two lines that install `spec` once, for the release namespace `namespace`. */
export function installCommands(spec: InstallSpec, namespace: string): string[] {
  const set = (spec.set ?? []).flatMap((v) => ['--set', v.replaceAll('{{ .target.namespace }}', namespace || '<your_namespace>')])
  return [
    `helm repo add ${spec.repo} ${spec.repoURL}`,
    ['helm', 'install', spec.release, `${spec.repo}/${spec.chart}`, '--version', spec.version, '--namespace', spec.namespace, '--create-namespace', ...set].join(' '),
  ]
}

/** A prerequisites fake as the server answers without a scan: every dependency in mode cluster, `notScanned`. */
export function clusterPrerequisites(body: PrerequisitesBody): Prerequisite[] {
  return Object.entries(body.profile.infrastructure ?? {}).flatMap(([dependency, choice]) => {
    const install = (INSTALL_SPECS as Record<string, InstallSpec | undefined>)[dependency]
    if (choice.mode !== 'cluster' || !install) return []
    const commands = installCommands(install, body.profile.target.namespace)
    return [{ dependency, title: dependency, reason: Reason.NotScanned, probe: dependency, install, commands }]
  })
}

/** A reachable scan of `context` that found nothing and suggests nothing. */
export function emptyScan(context: string): ScanResult {
  return { reachable: true, context, probes: [], suggestions: {} }
}

/** Stands in for the progress WebSocket; `pushProgress` delivers a frame to every open one. */
export class FakeProgressSocket extends EventTarget {
  static open = new Set<FakeProgressSocket>()
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  /** The event the next socket fires once constructed: `open`, `error`, or none to stay connecting. */
  static nextOutcome: 'open' | 'error' | undefined = 'open'
  readyState = FakeProgressSocket.CONNECTING

  constructor(readonly url: string) {
    super()
    FakeProgressSocket.open.add(this)
    const outcome = FakeProgressSocket.nextOutcome
    if (outcome === undefined) return
    queueMicrotask(() => {
      if (this.readyState === FakeProgressSocket.CLOSED) return
      this.readyState = outcome === 'open' ? FakeProgressSocket.OPEN : FakeProgressSocket.CLOSED
      this.dispatchEvent(new Event(outcome))
    })
  }

  close() {
    this.readyState = FakeProgressSocket.CLOSED
    FakeProgressSocket.open.delete(this)
  }
}

/** Sends `event` to every open progress socket. */
export function pushProgress(event: ProgressEvent) {
  for (const socket of FakeProgressSocket.open) socket.dispatchEvent(new MessageEvent('message', { data: JSON.stringify(event) }))
}

/** Answers GET /api/model with `model`, GET /api/cluster/contexts with `contexts(path)` and POST /api/load with
 *  `load(name, root)`; `root` is null when the upload lets the server detect it. The profile routes use `profiles`,
 *  the trial routes `trial`, the role routes `roles`, the foundation routes `foundations`, the dataspace routes `dataspace`,
 *  GET /api/infrastructure `infrastructure`, GET /api/cluster/scan `scan`, POST /api/prerequisites `prerequisites` and
 *  POST /api/ownership `ownership` (a number is an error status). */
export function mockApi(
  contexts: (path: string) => ContextsAnswer = () => ({ paths: [], contexts: [], current: '' }),
  model: ModelInfo = MODEL,
  load: (name: string, root: string | null) => LoadAnswer | Promise<LoadAnswer> = () => REPORT,
  profiles: ProfileFakes = {},
  trial: TrialFakes = {},
  roles: RoleFakes = {},
  foundations: FoundationFakes = {},
  dataspace: DataspaceFakes = {},
  infrastructure: (chart: string, version: string) => FoundationAnswer<InfrastructureList> = () => INFRASTRUCTURE,
  scan: (params: URLSearchParams) => ScanResult | number | Promise<ScanResult | number> = (params) => emptyScan(params.get('context') ?? ''),
  prerequisites: (body: PrerequisitesBody) => Prerequisite[] | number = () => [],
  ownership?: (body: OwnershipBody) => Ownership | number | Promise<Ownership | number>,
) {
  // By default ownership passes on the suggestions of the scan whose probes it is sent, as the server's merge does
  // when nothing is refused.
  const scanned = new Map<string, ScanResult['suggestions']>()
  const ownershipFake =
    ownership ?? ((body: OwnershipBody) => ({ ...emptyOwnership(), suggestions: (body.scan && scanned.get(JSON.stringify(body.scan.probes))) ?? {} }))
  vi.stubGlobal('WebSocket', FakeProgressSocket)
  const fakes = { ...PROFILE_DEFAULTS, ...profiles }
  const trialFakes = { ...TRIAL_DEFAULTS, ...trial }
  const roleFakes = { ...ROLE_DEFAULTS, ...roles }
  const foundationFakes = { ...foundationDefaults(), ...foundations }
  const dataspaceFakes = { ...DATASPACE_DEFAULTS, ...dataspace }
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const json = (body: unknown, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status }))
    if (url.pathname === '/api/model') return json(model)
    if (url.pathname === '/api/cluster/contexts') {
      const answer = contexts(url.searchParams.get('kubeconfig') ?? '')
      return typeof answer === 'number' ? json({ error: refusedKubeconfig(url.searchParams.get('kubeconfig') ?? '') }, answer) : json(answer)
    }
    if (url.pathname === '/api/load' && init?.method === 'POST') {
      const name = url.searchParams.get('name') ?? ''
      const answer = await load(name, url.searchParams.get('root'))
      return typeof answer === 'number' ? json({ error: refusedUpload(name, answer) }, answer) : json(answer)
    }
    const answer = <T,>(path: string, value: ProfileAnswer<T>) => (typeof value === 'number' ? json({ error: refusedProfile(path, value) }, value) : json(value))
    if (url.pathname === '/api/profile/recent') return answer('recent', await fakes.recent(url.searchParams))
    if (url.pathname === '/api/profile' && init?.method === 'PUT') {
      const body = JSON.parse(String(init.body)) as SaveBody
      return answer(body.path, fakes.save(body))
    }
    if (url.pathname === '/api/profile/open' && init?.method === 'POST') {
      const { path } = JSON.parse(String(init.body)) as { path: string }
      return answer(path, await fakes.open(path))
    }
    const trialAnswer = <T,>(value: TrialAnswer<T>) => (typeof value === 'number' ? json({ error: refusedTrial(value) }, value) : json(value))
    if (url.pathname === '/api/trial') return trialAnswer(await trialFakes.fetch())
    if (url.pathname === '/api/trial/write' && init?.method === 'POST') {
      const { dir } = JSON.parse(String(init.body)) as { dir: string }
      return trialAnswer(trialFakes.write(dir))
    }
    const roleAnswer = <T,>(value: RoleAnswer<T>) => (typeof value === 'number' ? json({ error: refusedRole(value) }, value) : json(value))
    if (url.pathname === '/api/roles') {
      return roleAnswer(await roleFakes.roles(url.searchParams.get('chart') ?? '', url.searchParams.get('version') ?? ''))
    }
    if (url.pathname === '/api/preset' && init?.method === 'POST') {
      return roleAnswer(roleFakes.preset(JSON.parse(String(init.body)) as PresetBody))
    }
    if (url.pathname === '/api/features' && init?.method === 'POST') {
      return roleAnswer(await roleFakes.features(JSON.parse(String(init.body)) as FeaturesBody))
    }
    const foundationAnswer = <T,>(value: FoundationAnswer<T>) => (typeof value === 'number' ? json({ error: refusedFoundations(value) }, value) : json(value))
    if (url.pathname === '/api/foundations') {
      return foundationAnswer(foundationFakes.foundations(url.searchParams.get('chart') ?? '', url.searchParams.get('version') ?? ''))
    }
    if (url.pathname === '/api/configuration' && init?.method === 'POST') {
      return foundationAnswer(foundationFakes.pages(JSON.parse(String(init.body)) as PagesBody))
    }
    if (url.pathname === '/api/configuration') {
      return foundationAnswer(foundationFakes.questions(url.searchParams.get('chart') ?? '', url.searchParams.get('version') ?? ''))
    }
    if (url.pathname === '/api/advanced' && init?.method === 'POST') {
      return foundationAnswer(foundationFakes.advanced(JSON.parse(String(init.body)) as AdvancedBody))
    }
    if (url.pathname === '/api/overrides' && (init?.method ?? 'GET') === 'GET') {
      return foundationAnswer(await foundationFakes.listOverrides())
    }
    if (url.pathname === '/api/overrides' && init?.method === 'POST') {
      const answer = foundationFakes.setOverride(JSON.parse(String(init.body)) as OverrideBody)
      return typeof answer === 'object' && 'status' in answer ? json(answer.body, answer.status) : foundationAnswer(answer)
    }
    if (url.pathname === '/api/overrides' && init?.method === 'DELETE') {
      return foundationAnswer(foundationFakes.removeOverride(url.searchParams.get('path') ?? ''))
    }
    if (url.pathname === '/api/expert' && init?.method === 'POST') {
      return foundationAnswer(foundationFakes.expert(JSON.parse(String(init.body)) as PagesBody))
    }
    if (url.pathname === '/api/expert' && init?.method === 'PUT') {
      const answer = foundationFakes.saveExpert(JSON.parse(String(init.body)) as ExpertSaveBody)
      return typeof answer === 'object' && 'status' in answer ? json(answer.body, answer.status) : foundationAnswer(answer)
    }
    if (url.pathname === '/api/validate/layers' && init?.method === 'POST') {
      return foundationAnswer(await foundationFakes.validateLayers(JSON.parse(String(init.body)) as RenderBody))
    }
    if (url.pathname === '/api/validate' && init?.method === 'POST') {
      return foundationAnswer(foundationFakes.validate(String(init.body), url.searchParams))
    }
    if (url.pathname === '/api/generate' && init?.method === 'POST') {
      const answer = await foundationFakes.generate(JSON.parse(String(init.body)) as GenerateBody)
      return typeof answer === 'object' && 'status' in answer ? json(answer.body, answer.status) : foundationAnswer(answer)
    }
    if (url.pathname === '/api/render' && init?.method === 'POST') {
      return foundationAnswer(await foundationFakes.render(JSON.parse(String(init.body)) as RenderBody))
    }
    const dataspaceAnswer = <T,>(value: DataspaceAnswer<T>) => (typeof value === 'number' ? json({ error: refusedDataspace(value) }, value) : json(value))
    if (url.pathname === '/api/dataspace/check' && init?.method === 'POST') {
      const { url: address } = JSON.parse(String(init.body)) as { url: string }
      return dataspaceAnswer(await dataspaceFakes.check(address))
    }
    if (url.pathname === '/api/dataspace/import' && init?.method === 'POST') {
      return dataspaceAnswer(await dataspaceFakes.import(JSON.parse(String(init.body)) as ImportBody))
    }
    if (url.pathname === '/api/infrastructure') {
      const answer = infrastructure(url.searchParams.get('chart') ?? '', url.searchParams.get('version') ?? '')
      return typeof answer === 'number' ? json({ error: refusedInfrastructure(answer) }, answer) : json(answer)
    }
    if (url.pathname === '/api/cluster/scan') {
      const answer = await scan(url.searchParams)
      if (typeof answer !== 'number') scanned.set(JSON.stringify(answer.probes), answer.suggestions)
      return typeof answer === 'number' ? json({ error: `scan refused (${answer})` }, answer) : json(answer)
    }
    if (url.pathname === '/api/prerequisites' && init?.method === 'POST') {
      const answer = prerequisites(JSON.parse(String(init.body)) as PrerequisitesBody)
      return typeof answer === 'number' ? json({ error: `prerequisites refused (${answer})` }, answer) : json({ prerequisites: answer })
    }
    if (url.pathname === '/api/ownership' && init?.method === 'POST') {
      const answer = await ownershipFake(JSON.parse(String(init.body)) as OwnershipBody)
      return typeof answer === 'number' ? json({ error: `ownership refused (${answer})` }, answer) : json(answer)
    }
    return json({ error: 'not found' }, HTTP_NOT_FOUND)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}
