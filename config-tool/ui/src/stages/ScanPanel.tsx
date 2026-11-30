/** Stage 4's detection panel: the read-only cluster scan, its findings and the degraded paths (ADR 0028). */
import { useEffect, useRef, useState } from 'react'
import { connectProgress } from '../api/client'
import { fetchScan, ProbeId, ProbeStatus, scanNonce, scanProgressOf, type ProbeResult, type ScanResult } from '../api/scan'
import { INFRA_SOURCE_DETECTED } from '../state/answers'
import { useStore } from '../state/context'
import { currentScanResult, hiddenDependencies, ScanBlocker, scanKeyOf, scannedFor, ScanStatus, type ScanKey } from '../state/scan'
import {
  couldNotCheckText,
  couldNotReadText,
  DETECTION_HEADING,
  FILE_ONLY_TEXT,
  foundInText,
  foundText,
  NO_CONTEXT_TEXT,
  NO_RELEASE_TEXT,
  NO_TARGET_TEXT,
  notFoundText,
  progressText,
  READ_ONLY_LINE,
  reasonText,
  RELEASES_DRIVER_NOTE,
  SCAN_AGAIN,
  UNKNOWN_REASON,
  scanFailedText,
  scanningText,
  unreachableText,
} from './infrastructureText'

const PROBE_COUNT = Object.keys(ProbeId).length

const BLOCKER_TEXT: Record<ScanBlocker, string> = {
  [ScanBlocker.NoTarget]: NO_TARGET_TEXT,
  [ScanBlocker.File]: FILE_ONLY_TEXT,
  [ScanBlocker.NoContext]: NO_CONTEXT_TEXT,
  [ScanBlocker.NoRelease]: NO_RELEASE_TEXT,
}

/** The socket events after which the scan request is sent: open, or the socket failed and progress is lost anyway. */
const SOCKET_READY_EVENTS = ['open', 'error', 'close'] as const

/** Scans whenever the Target's key has no scan, or on demand; re-applies a finished scan's suggestions on each visit. */
function useScan(key: ScanKey | undefined): () => void {
  const { state, dispatch } = useStore()
  const latest = useRef(state)
  const [round, setRound] = useState(0)
  const lastRound = useRef(round)
  const keyText = key ? JSON.stringify(key) : ''

  useEffect(() => {
    latest.current = state
  }, [state])

  useEffect(() => {
    if (keyText === '') return
    const scanKey = JSON.parse(keyText) as ScanKey
    const forced = round !== lastRound.current
    lastRound.current = round
    if (!forced && scannedFor(latest.current.session.scan, scanKey)) return
    const id = scanNonce()
    const controller = new AbortController()
    dispatch({ type: 'scanStarted', key: scanKey, id })
    const socket = connectProgress((event) => {
      const progress = scanProgressOf(event, id)
      if (progress) dispatch({ type: 'scanProbe', id, ...progress })
    })
    const { kubeconfig, context, release, namespace, chart, chartVersion } = scanKey
    let sent = false
    // The server keeps no replay of progress events, so the request waits for the socket; a broken socket never blocks it.
    const send = () => {
      if (sent || controller.signal.aborted) return
      sent = true
      fetchScan({ kubeconfig, context, release, namespace, chart, version: chartVersion, id }, controller.signal)
        .then(
          (result) => dispatch({ type: 'scanFinished', id, result }),
          (err: Error) => dispatch(controller.signal.aborted ? { type: 'scanAborted', id } : { type: 'scanFailed', id, error: err.message }),
        )
        .finally(() => socket.close())
    }
    if (socket.readyState === WebSocket.OPEN) send()
    for (const type of SOCKET_READY_EVENTS) socket.addEventListener(type, send, { once: true })
    return () => {
      controller.abort()
      socket.close()
      // An unsent request has no rejection to report the abort, so the scan would stay `scanning` for good.
      if (!sent) dispatch({ type: 'scanAborted', id })
    }
  }, [keyText, round, dispatch])

  const result = currentScanResult(state.answers, state.session)
  const { dependencies } = state
  // Runs on each visit, so a dependency a feature change has just shown gets its pre-selection without a new scan.
  useEffect(() => {
    if (!result || !dependencies) return
    dispatch({ type: 'applyDetection', suggestions: result.suggestions, hidden: hiddenDependencies(dependencies, latest.current.answers) })
  }, [result, dependencies, dispatch])

  return () => setRound((r) => r + 1)
}

/** The found, not-found and could-not-read lines of a reachable scan. */
function Findings({ result }: { result: ScanResult }) {
  const found = result.probes.filter((p) => p.status === ProbeStatus.Found)
  const notFound = result.probes.filter((p) => p.status === ProbeStatus.NotFound).map((p) => p.id)
  const unread = (p: ProbeResult) =>
    p.status === ProbeStatus.Denied ? [couldNotReadText(p.id, reasonText(p.reason))] : (p.denied ?? []).map((part) => couldNotReadText(p.id, part))
  const problems = result.probes.flatMap((p) => (p.status === ProbeStatus.Failed ? [couldNotCheckText(p.id, p.reason)] : unread(p)))
  const releasesRead = result.probes.some((p) => p.id === ProbeId.Releases && (p.status === ProbeStatus.Found || p.status === ProbeStatus.NotFound))
  return (
    <>
      {found.length > 0 && (
        <>
          <p>{foundInText(result.context)}</p>
          <ul aria-label={foundInText(result.context)}>
            {found.map((p) => (
              <li key={p.id}>{foundText(p)}</li>
            ))}
          </ul>
        </>
      )}
      {notFound.length > 0 && <p>{notFoundText(notFound)}</p>}
      {problems.map((line) => (
        <p key={line}>{line}</p>
      ))}
      {releasesRead && <p className="hint">{RELEASES_DRIVER_NOTE}</p>}
    </>
  )
}

/** The detection panel at the top of Stage 4; nothing in it blocks or counts as open. */
export function ScanPanel() {
  const { state } = useStore()
  const scanKey = scanKeyOf(state.answers, state.session)
  const key = 'key' in scanKey ? scanKey.key : undefined
  const rescan = useScan(key)
  const scan = key && scannedFor(state.session.scan, key) ? state.session.scan : undefined
  const cluster = !('blocker' in scanKey) || (scanKey.blocker !== ScanBlocker.File && scanKey.blocker !== ScanBlocker.NoTarget)
  const kept = Object.values(state.answers.infrastructure).some((c) => c.source === INFRA_SOURCE_DETECTED)
  const context = state.answers.target.context ?? ''
  return (
    <section className="panel" aria-labelledby="detection-heading">
      <h2 id="detection-heading">{DETECTION_HEADING}</h2>
      {'blocker' in scanKey && <p className="hint">{BLOCKER_TEXT[scanKey.blocker]}</p>}
      <div role="status" aria-live="polite">
        {scan?.status === ScanStatus.Scanning && (
          <>
            <p>{scanningText(scan.key.context, scan.progress.length, PROBE_COUNT)}</p>
            <ul>
              {scan.progress.map((p) => (
                <li key={p.probe}>{progressText(p.probe, p.status)}</li>
              ))}
            </ul>
          </>
        )}
      </div>
      {scan?.status === ScanStatus.Done && scan.result && <Findings result={scan.result} />}
      {scan?.status === ScanStatus.Unreachable && (
        <p className="hint">{unreachableText(context, scan.result?.reasonText ?? UNKNOWN_REASON, kept)}</p>
      )}
      {scan?.status === ScanStatus.Failed && <p className="hint">{scanFailedText(scan.error ?? '')}</p>}
      {cluster && (
        <>
          <button type="button" onClick={rescan} disabled={!key || scan?.status === ScanStatus.Scanning}>
            {SCAN_AGAIN}
          </button>
          <p className="hint">{READ_ONLY_LINE}</p>
        </>
      )}
    </section>
  )
}
