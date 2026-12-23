/** Stage 1's other participants: the shared-cluster answer, the releases found, collisions and free names (ADR 0041). */
import { Collision, RECONFIGURABLE, type Ownership, type TargetCollision } from '../api/ownership'
import { ProbeId, ProbeStatus } from '../api/scan'
import { useStore } from '../state/context'
import { lookupKeyOf, participantsScan, reconfiguring, ScanSlot, ScanStatus } from '../state/scan'
import {
  ALREADY_DETECTED_HINT,
  DETECTED_HEADING,
  freeTargetText,
  LOOKUP_BUTTON,
  lookingText,
  lookupFailedText,
  lookupUnreachableText,
  namespaceTakenText,
  noneFoundText,
  ownershipFailedText,
  otherChartText,
  otherNamespaceText,
  reconfigureLabel,
  reconfiguringText,
  releasesPartialText,
  releasesUnreadText,
  releaseText,
  sameReleaseText,
  SHARED_CLUSTER_HINT,
  SHARED_CLUSTER_LABEL,
  UNDO,
  uninstalledText,
  unmanagedText,
  USE_FREE,
} from './targetText'
import { UNKNOWN_REASON } from './infrastructureText'
import { useScan } from './useScan'

const COLLISION_TEXT: Record<Collision, (c: TargetCollision) => string> = {
  [Collision.OtherNamespace]: (c) => otherNamespaceText(c.release),
  [Collision.NamespaceTaken]: (c) => namespaceTakenText(c.release),
  [Collision.OtherChart]: (c) => otherChartText(c.release),
  [Collision.SameRelease]: (c) => sameReleaseText(c.release),
  [Collision.Unmanaged]: (c) => unmanagedText(c.release),
  [Collision.Uninstalled]: (c) => uninstalledText(c.release),
}

/** The collisions shown under the namespace field; every other kind is about the release name. */
const NAMESPACE_COLLISIONS: readonly Collision[] = [Collision.NamespaceTaken]
const RELEASE_COLLISIONS: readonly Collision[] = [
  Collision.OtherNamespace,
  Collision.OtherChart,
  Collision.SameRelease,
  Collision.Unmanaged,
  Collision.Uninstalled,
]

function reconfigured(state: ReturnType<typeof useStore>['state']): boolean {
  return reconfiguring(state.answers, state.reconfigure)
}

/** The error lines of `kinds` among the collisions; a confirmed reconfigurable one shows as reconfigured instead. */
function CollisionLines({ ownership, kinds }: { ownership?: Ownership; kinds: readonly Collision[] }) {
  const { state, dispatch } = useStore()
  const confirmed = reconfigured(state)
  const lines = ownership?.collisions.filter((c) => kinds.includes(c.kind)) ?? []
  return (
    <>
      {lines.map((c) =>
        RECONFIGURABLE.includes(c.kind) && confirmed ? (
          <p key={c.kind} className="hint" role="status">
            {reconfiguringText(c.release.name)}{' '}
            <button type="button" className="link" onClick={() => dispatch({ type: 'setReconfigure', confirmed: false })}>
              {UNDO}
            </button>
          </p>
        ) : (
          <p key={`${c.kind}/${c.release.namespace}/${c.release.name}`} className="field-error">
            {COLLISION_TEXT[c.kind](c)}
            {RECONFIGURABLE.includes(c.kind) && (
              <>
                {' '}
                <button type="button" onClick={() => dispatch({ type: 'setReconfigure', confirmed: true })}>
                  {reconfigureLabel(c.release.name)}
                </button>
              </>
            )}
          </p>
        ),
      )}
    </>
  )
}

/** The collision lines of the namespace field. */
export function NamespaceCollisions({ ownership }: { ownership?: Ownership }) {
  return <CollisionLines ownership={ownership} kinds={NAMESPACE_COLLISIONS} />
}

/** The collision lines of the release name field. */
export function ReleaseCollisions({ ownership }: { ownership?: Ownership }) {
  return <CollisionLines ownership={ownership} kinds={RELEASE_COLLISIONS} />
}

/** The free namespace and release name with one button taking both; hidden once a confirmed reconfigure is all that
 *  collided. */
export function FreeTargetLine({ ownership }: { ownership?: Ownership }) {
  const { state, dispatch } = useStore()
  const free = ownership?.freeTarget
  if (!ownership || !free) return null
  const confirmed = reconfigured(state)
  const open = ownership.collisions.filter((c) => !(confirmed && RECONFIGURABLE.includes(c.kind)))
  if (confirmed && open.length === 0) return null
  return (
    <p className="hint">
      {freeTargetText(free.namespace, free.releaseName)}{' '}
      <button type="button" onClick={() => dispatch({ type: 'setTarget', target: { namespace: free.namespace, releaseName: free.releaseName } })}>
        {USE_FREE}
      </button>
    </p>
  )
}

/** Why the scan Stage 1 lists from says nothing about other releases, or undefined when it does. */
function lookupStatusText(
  ownership: Ownership | undefined,
  error: string | undefined,
  scan: ReturnType<typeof participantsScan>,
): string | undefined {
  if (!scan) return undefined
  const context = scan.key.context
  switch (scan.status) {
    case ScanStatus.Scanning:
      return lookingText(context)
    case ScanStatus.Unreachable:
      return lookupUnreachableText(context, scan.result?.reasonText ?? UNKNOWN_REASON)
    case ScanStatus.Failed:
      return lookupFailedText(scan.error ?? UNKNOWN_REASON)
  }
  const releases = scan.result?.probes.find((p) => p.id === ProbeId.Releases)
  if (releases && (releases.status === ProbeStatus.Denied || releases.status === ProbeStatus.Failed)) return releasesUnreadText(releases.reason)
  if (error !== undefined) return ownershipFailedText(error)
  if (releases?.denied?.length) return releasesPartialText(releases.denied, (ownership?.otherReleases.length ?? 0) > 0)
  return ownership && ownership.otherReleases.length === 0 ? noneFoundText(context) : undefined
}

/** The shared-cluster checkbox, the names-free lookup and the read-only list of the releases found; `error` is a
 *  failed ownership request. */
export function Participants({ ownership, error }: { ownership?: Ownership; error?: string }) {
  const { state, dispatch } = useStore()
  const target = state.answers.target
  const lookupKey = lookupKeyOf(state.answers, state.session)
  const look = useScan(lookupKey, ScanSlot.Lookup, false)
  const scan = participantsScan(state.answers, state.session)
  const releases = ownership?.otherReleases ?? []
  const status = lookupStatusText(ownership, error, scan)
  return (
    <div className="panel">
      <label className="inline">
        <input
          type="checkbox"
          checked={target.sharedCluster ?? false}
          onChange={(e) => dispatch({ type: 'setTarget', target: { sharedCluster: e.target.checked } })}
        />{' '}
        {SHARED_CLUSTER_LABEL}
      </label>
      <p className="hint">{releases.length > 0 ? ALREADY_DETECTED_HINT : SHARED_CLUSTER_HINT}</p>
      {lookupKey && (
        <button type="button" disabled={state.session.lookup?.status === ScanStatus.Scanning} onClick={look}>
          {LOOKUP_BUTTON}
        </button>
      )}
      {status && <p className="hint">{status}</p>}
      {releases.length > 0 && (
        <>
          <p>{DETECTED_HEADING}</p>
          <ul aria-label={DETECTED_HEADING}>
            {releases.map((r) => (
              <li key={`${r.namespace}/${r.name}/${r.chart}`}>{releaseText(r)}</li>
            ))}
          </ul>
        </>
      )}
    </div>
  )
}
