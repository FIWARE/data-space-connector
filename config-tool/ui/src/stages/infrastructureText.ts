/** The Infrastructure stage's copy (ADR 0036); every dependency, mode and question text is bundle data. */
import { appliedWithoutHelm, labelsOnly } from '../api/ownership'
import { Reason } from '../api/prerequisites'
import { DEPLOYMENTS_RESOURCE, FindingKind, ProbeId, ProbeStatus, type ProbeResult, type ScanFinding, type ScanReason, type ScanResult } from '../api/scan'

export const INFRASTRUCTURE_HEADING = 'Infrastructure — what is already there, what should be installed'
export const DEVELOPMENT_BADGE = 'suitable for development'
export const PRODUCTION_LINK = 'For production ↗'
export const WARNING_LINK = 'How to install it once ↗'
export const WARNING_PREFIX = '⚠'
export const DERIVED_BADGE = 'derived'
export const DERIVED_PENDING = 'Derived once the answers it comes from are given.'
export const SECRETS_NOTE = 'The tool does not create these Secrets. They are listed in NEXT_STEPS.md.'
export const COMPONENTS_HEADING = 'Per component'
export const COMPONENTS_HINT = 'A derived value follows the answers above until you type over it.'
export const NO_DEPENDENCIES = 'This chart version has nothing to integrate with.'

/** The "writes" disclosure's summary, e.g. "writes 3 keys". */
export function writesText(count: number): string {
  return `writes ${count} key${count === 1 ? '' : 's'}`
}

/** The accessible name of a mode's key list. */
export function writesListLabel(mode: string): string {
  return `Keys ${mode} writes`
}

/** The link to a dependency's doc, e.g. "About TLS certificates (cert-manager) ↗". */
export function aboutLink(title: string): string {
  return `About ${title} ↗`
}

/** Names the ingresses whose rows wait for their host: an answer renders nothing until Stage 3 resolves it. */
export function pendingIngressesText(labels: readonly string[]): string {
  return `Asked once the host is known (Stage 3): ${labels.join(', ')}.`
}

/** The detection panel's copy (ADR 0038); names, namespaces and versions come from the scan. */
export const DETECTION_HEADING = 'Detected in the cluster'
export const READ_ONLY_LINE = 'Detection only reads the cluster (get and list). Nothing is written to it until you press Install.'
export const SCAN_AGAIN = 'Scan again'
export const NO_TARGET_TEXT = 'Choose on Target where the values go to detect what is in the cluster.'
export const FILE_ONLY_TEXT = 'File only — there is no cluster to look at; every mode is offered.'
export const NO_CONTEXT_TEXT = 'No kube context chosen on Target.'
export const NO_RELEASE_TEXT = 'Enter the release name and namespace on Target to detect what is in the cluster.'
export const RELEASES_DRIVER_NOTE = 'Releases stored with HELM_DRIVER=configmap or sql are not seen.'

const PROBE_LABELS: Record<string, string> = {
  [ProbeId.CertManager]: 'cert-manager',
  [ProbeId.PostgresOperator]: 'PostgreSQL operator (Zalando)',
  [ProbeId.MongoOperator]: 'MongoDB operator',
  [ProbeId.IngressClasses]: 'IngressClasses',
  [ProbeId.StorageClasses]: 'StorageClasses',
  [ProbeId.OTel]: 'OpenTelemetry CRDs',
  [ProbeId.Releases]: 'Connector and trust-anchor releases',
}

const OTEL_OPERATOR_LABEL = 'OpenTelemetry operator'

const STATUS_TEXT: Record<ProbeStatus, string> = {
  found: 'found',
  notFound: 'not found',
  denied: 'could not read',
  failed: 'failed',
}

const REASON_TEXT: Record<ScanReason, string> = {
  unreachable: 'the cluster did not answer',
  unauthorized: 'the credentials were refused',
  forbidden: 'the kube context may not list it',
  timeout: 'it took too long',
  failed: 'the cluster reported an error',
  kubeconfig: 'the kubeconfig cannot be used',
}

/** A probe's name on the panel. */
export function probeLabel(probe: string): string {
  return PROBE_LABELS[probe] ?? probe
}

/** One progress line, e.g. "cert-manager: found". */
export function progressText(probe: string, status: ProbeStatus): string {
  return `${probeLabel(probe)}: ${STATUS_TEXT[status] ?? status}`
}

/** The progress summary while a scan runs. */
export function scanningText(context: string, done: number, total: number): string {
  return `Scanning ${context}… ${done} of ${total} checks done.`
}

/** Why a probe or a part of one gave no answer. */
export function reasonText(reason: ScanReason | undefined): string {
  return REASON_TEXT[reason ?? 'failed'] ?? REASON_TEXT.failed
}

/** The heading of the found lines. */
export function foundInText(context: string): string {
  return `Found in ${context}:`
}

/** The probes that found nothing. */
export function notFoundText(probes: readonly string[]): string {
  return `Not found: ${probes.map(probeLabel).join(', ')}.`
}

/** A probe the kube context may not read, or a part of a found one, e.g. "Could not read: cert-manager (issuers…)". */
export function couldNotReadText(probe: string, detail: string): string {
  return `Could not read: ${probeLabel(probe)} (${detail}).`
}

/** A probe that failed for another reason. */
export function couldNotCheckText(probe: string, reason: ScanReason | undefined): string {
  return `Could not check ${probeLabel(probe)}: ${reasonText(reason)}.`
}

/** The scan request itself failed (a server error, not a cluster outcome). */
export function scanFailedText(error: string): string {
  return `The scan did not run: ${error}. Every mode is offered.`
}

/** Stands in for the server's reason sentence when a result carries none. */
export const UNKNOWN_REASON = 'The cluster call failed.'

/** An unreachable context; `reason` is the server's fixed sentence, `kept` when choices an earlier scan of it
 *  pre-selected stay. */
export function unreachableText(context: string, reason: string, kept: boolean): string {
  const tail = kept
    ? `Every mode is offered. The choices an earlier scan of ${context} pre-selected stay, marked on their cards.`
    : 'Every mode is offered, nothing is pre-selected.'
  return `Could not reach ${context}: ${reason} ${tail}`
}

/** The badge on a card whose mode a scan pre-selected. */
export function detectedBadge(context: string): string {
  return `pre-selected by detection in ${context}`
}

function named(f: ScanFinding): string {
  return f.namespace ? `${f.namespace}/${f.name}` : f.name
}

function classes(items: readonly ScanFinding[], detail: string): string {
  return items.map((f) => `${f.name} (${f.default ? 'default; ' : ''}${detail} ${f.detail ?? ''})`).join(', ')
}

function controllers(label: string, p: ProbeResult): string {
  const seen = (p.items ?? []).filter((f) => f.kind === FindingKind.Controller)
  if (seen.length === 0) {
    const why = p.denied?.includes(DEPLOYMENTS_RESOURCE) ? 'its Deployments could not be read' : 'none is running'
    return `${label}: its API is served, but no controller was seen (${why}), so nothing is pre-selected`
  }
  return seen
    .map((c) => `${label}${c.version ? ` ${c.version}` : ''} found in ${c.namespace ?? ''}${c.ownRelease ? ' (installed by this release)' : ''}`)
    .join('; ')
}

function issuers(p: ProbeResult): string {
  const items = p.items ?? []
  const cluster = items.filter((f) => f.kind === FindingKind.ClusterIssuer).map(named)
  const own = items.filter((f) => f.kind === FindingKind.Issuer).map(named)
  return [cluster.length > 0 ? `ClusterIssuers: ${cluster.join(', ')}` : '', own.length > 0 ? `Issuers: ${own.join(', ')}` : '']
    .filter(Boolean)
    .map((part) => `, ${part}`)
    .join('')
}

/** The line a found probe gives, e.g. "cert-manager v1.21.0 found in cert-manager, ClusterIssuers: a, b". */
export function foundText(p: ProbeResult): string {
  const label = probeLabel(p.id)
  const items = p.items ?? []
  switch (p.id) {
    case ProbeId.CertManager:
      return `${controllers(label, p)}${issuers(p)}`
    case ProbeId.PostgresOperator:
    case ProbeId.MongoOperator:
      return controllers(label, p)
    case ProbeId.IngressClasses:
      return `${label}: ${classes(items, 'controller')}`
    case ProbeId.StorageClasses:
      return `${label}: ${classes(items, 'provisioner')}`
    case ProbeId.OTel: {
      const crds = items.filter((f) => f.kind === FindingKind.Resource)
      return `${label}: ${crds.map((f) => `${f.name}${f.version ? ` (${f.version})` : ''}`).join(', ')}; ${controllers(OTEL_OPERATOR_LABEL, p)}`
    }
    case ProbeId.Releases:
      return `Releases: ${items.map((f) => `${f.name} in ${f.namespace ?? ''} (${f.detail ?? ''} ${f.version ?? ''}, ${f.state ?? ''})`).join(', ')}`
    default:
      return `${label}: ${items.map(named).join(', ')}`
  }
}

/** The found line of the probe behind `dependency`'s suggestion, if the scan found it. */
export function detectionLine(result: ScanResult | undefined, dependency: string): string | undefined {
  const probe = result?.probes.find((p) => p.id === result.suggestions[dependency]?.probe)
  return probe?.status === ProbeStatus.Found ? foundText(probe) : undefined
}

/** The missing-prerequisite panel's copy (ADR 0039); chart, version, commands and the why line are bundle data. */
export const PREREQUISITE_NEVER_RUNS = 'dsc-config never runs this command. It is yours to run before installing the connector.'
export const PREREQUISITE_COPY = 'Copy commands'
export const PREREQUISITE_RUN = 'Run this for me'
export const PREREQUISITE_DOC_LINK = 'Installing the operators once ↗'

const PREREQUISITE_REASON_TEXT: Record<Reason, string> = {
  [Reason.NotScanned]: 'No cluster scan has run; if it is already installed, ignore this.',
  [Reason.NotFound]: 'The cluster scan did not find it.',
  [Reason.NoController]: 'The cluster scan found its CRDs but no running controller.',
  [Reason.OwnRelease]: 'The operator found is installed by this release and goes away when you switch to cluster.',
  [Reason.Unknown]: 'The cluster scan could not check for it; if it is already installed, ignore this.',
}

/** The panel's heading, e.g. "Install cert-manager first". */
export function prerequisiteHeading(title: string): string {
  return `Install ${title} first`
}

/** Why the prerequisite counts as missing. */
export function prerequisiteReasonText(reason: Reason): string {
  return PREREQUISITE_REASON_TEXT[reason]
}

/** The pinned version next to the upstream chart, e.g. "version 1.15.1". */
export function pinnedVersionText(version: string): string {
  return `version ${version}`
}

/** What a Secret-name field's Secret must hold; `purpose` is bundle data. */
export function secretKeysText(keys: readonly string[], purpose: string): string {
  const held = `This Secret must hold the ${keys.length === 1 ? 'key' : 'keys'} ${keys.join(', ')}.`
  return purpose ? `${held} ${purpose}` : held
}

/** Stands in for a key an answer not given yet names, so the note reads "the key named in "Token key"". */
export function pendingKeyText(label: string): string {
  return `named in "${label}"`
}

/** The note below a mode that excludes features (ADR 0040); the titles are bundle data. */
export function excludesText(titles: readonly string[]): string {
  return `This turns off ${titles.join(', ')}: the existing service provides the issuance, and Stage 5 no longer offers them.`
}

/** The heading over the list elements of a mode that the loaded file keeps from being written (`Tree.Withheld`). */
export const WITHHELD_HEADING = 'Not written because of the loaded file:'

/** The badge on a card whose mode was switched to `cluster` because `bundled` was refused (ADR 0041). */
export const REFUSED_BADGE = 'pre-selected because this operator already runs in the cluster or another participant runs here'
/** The marking of a `bundled` the loaded values file turns on without a stored mode. */
export const LOADED_BUNDLED_BADGE = 'turned on in the loaded values file'
export const DECLARED_TEXT = 'You said another participant runs in this cluster.'
export const REFUSAL_LINK = 'Why only one release may install it ↗'
export const USE_CLUSTER = 'Use the one already in the cluster'
export const KEEP_BUNDLED = 'Keep it'
export const SWITCH_TO_CLUSTER = 'Switch'

/** The line of a refusal the scan could not verify. */
export function unverifiedText(title: string): string {
  return `Could not see who runs ${title}; keep this only if this release installed it.`
}

/** The `otherRelease` reason line. */
export function otherReleaseText(release: { name: string; namespace: string; sources?: string[]; helmUnread?: boolean }): string {
  const found = appliedWithoutHelm(release)
    ? ` It was ${OTHER_RELEASE_LABELS_NOTE}.`
    : labelsOnly(release)
      ? ` It was ${OTHER_RELEASE_HELM_UNREAD_NOTE}.`
      : ''
  return `${release.name} in ${release.namespace} already runs a connector or Trust Anchor in this cluster.${found}`
}

/** How a refusing release was found when no Helm release Secret holds it. */
export const OTHER_RELEASE_LABELS_NOTE = 'found by its labels, applied without Helm (e.g. by Argo CD)'
/** How a refusing release was found by its labels when the release Secrets could not be read. */
export const OTHER_RELEASE_HELM_UNREAD_NOTE = 'found by its labels; Helm releases could not be read'

/** The `foreignController` reason line of one controller; an unannotated one cannot be traced to a release. */
export function foreignControllerText(title: string, controller: ScanFinding): string {
  const version = controller.version ? ` ${controller.version}` : ''
  const owner = controller.releaseName
    ? `, installed by release ${controller.releaseName} in ${controller.releaseNamespace ?? ''}`
    : ', without Helm release annotations (helm template, GitOps), so the tool cannot tell which release owns it'
  return `${title}${version} already runs in ${controller.namespace ?? ''}${owner}.`
}

/** What switching a `bundled` to the cluster's one does when this release installed it. */
export function switchText(title: string, note: string): string {
  const also = note ? `, ${note}` : ''
  return `If this release installed ${title}, switching uninstalls it on the next upgrade${also}.`
}

/** The title of the confirmation an unverified switch needs. */
export function switchConfirmTitle(title: string): string {
  return `Use the ${title} already in the cluster?`
}
