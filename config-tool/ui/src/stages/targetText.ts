/** Wording of Stage 1's other participants: the shared-cluster answer, the lookup, collisions and free names. */
import type { Release } from '../api/ownership'
import type { ScanReason } from '../api/scan'
import { reasonText } from './infrastructureText'

export const SHARED_CLUSTER_LABEL = 'Another connector or Trust Anchor already runs in this cluster'
export const SHARED_CLUSTER_HINT =
  "Stage 4 then pre-selects the operators already in the cluster, except those this release's loaded values already install."
export const ALREADY_DETECTED_HINT = 'Already detected; Stage 4 treats the cluster as shared either way.'
export const LOOKUP_BUTTON = 'Look for connectors in this cluster'
export const DETECTED_HEADING = 'Detected:'
export const USE_FREE = 'Use these'
export const UNDO = 'Undo'

/** The lookup in flight. */
export function lookingText(context: string): string {
  return `Looking for connectors in ${context}…`
}

/** A cluster without another connector or Trust Anchor release. */
export function noneFoundText(context: string): string {
  return `No other connector or Trust Anchor found in ${context}.`
}

/** The `releases` probe gave no answer, so only the checkbox tells. */
export function releasesUnreadText(reason: ScanReason | undefined): string {
  return `Could not list the releases in this cluster: ${reasonText(reason)}. Tick the box if another connector or Trust Anchor runs here.`
}

/** The lookup's context did not answer; `reason` is the server's fixed sentence. */
export function lookupUnreachableText(context: string, reason: string): string {
  return `Could not reach ${context}: ${reason}`
}

/** The lookup request itself failed. */
export function lookupFailedText(error: string): string {
  return `The lookup did not run: ${error}.`
}

/** The scan ran but the ownership request failed, so nothing is known about other releases yet. */
export function ownershipFailedText(error: string): string {
  return `Could not judge the releases found: ${error}. Correct the namespace or release name, or look again.`
}

/** One detected release, e.g. "provider in provider — data-space-connector 10.16.0, deployed". */
export function releaseText(r: Release): string {
  const chart = r.version ? `${r.chart} ${r.version}` : r.chart
  return `${r.name} in ${r.namespace} — ${r.state ? `${chart}, ${r.state}` : chart}`
}

/** The target's release name is taken in another namespace; cluster-scoped objects are named after it. */
export function otherNamespaceText(r: Release): string {
  return `Release name ${r.name} is already used in namespace ${r.namespace} (${r.chart}). Its cluster-wide objects are named after the release, so the name must be free in the whole cluster.`
}

/** The target's namespace already holds a release whose objects would collide with the target's. */
export function namespaceTakenText(r: Release): string {
  return `Namespace ${r.namespace} already holds the ${r.chart} release ${r.name}, which renders objects of the same name.`
}

/** A release of the other chart has the target's namespace and name. */
export function otherChartText(r: Release): string {
  return `${r.name} in ${r.namespace} is a ${r.chart} release, not one of the chart configured here.`
}

/** A release of the target's chart, namespace and name: the one reopened, or a second participant with the same names. */
export function sameReleaseText(r: Release): string {
  return `${r.name} already exists in ${r.namespace}. Confirm that you reconfigure it, or install this participant under free names.`
}

/** A release of the target's namespace and name was uninstalled with its history kept; Helm still holds the name. */
export function uninstalledText(r: Release): string {
  return `${r.name} in ${r.namespace} was uninstalled with its history kept, and Helm refuses to install that name there again. Use free names, or purge the history with helm uninstall ${r.name} -n ${r.namespace}.`
}

/** The confirmation offered for the same release. */
export function reconfigureLabel(name: string): string {
  return `Reconfigure the existing release ${name}`
}

/** The confirmed same release. */
export function reconfiguringText(name: string): string {
  return `Reconfiguring the existing release ${name}.`
}

/** The free namespace and release name. */
export function freeTargetText(namespace: string, releaseName: string): string {
  return `Free: namespace ${namespace}, release name ${releaseName}.`
}
