/** The read-only cluster scan as a hook, shared by Stage 4's scan and Stage 1's names-free lookup (ADR 0038, 0041). */
import { useEffect, useRef, useState } from 'react'
import { connectProgress } from '../api/client'
import { fetchScan, scanNonce, scanProgressOf } from '../api/scan'
import { useStore } from '../state/context'
import { ScanSlot, slotFresh, type ScanKey } from '../state/scan'

/** The socket events after which the scan request is sent: open, or the socket failed and progress is lost anyway. */
const SOCKET_READY_EVENTS = ['open', 'error', 'close'] as const

/**
 * Scans `key` into the session's `slot` on demand, and with `auto` also whenever the slot holds no scan for it.
 * Returns the trigger; leaving the screen aborts a scan in flight, which is then forgotten.
 */
export function useScan(key: ScanKey | undefined, slot: ScanSlot = ScanSlot.Scan, auto = true): () => void {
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
    if (!forced && (!auto || slotFresh(slot, latest.current.session[slot], scanKey))) return
    const id = scanNonce()
    const controller = new AbortController()
    dispatch({ type: 'scanStarted', key: scanKey, id, slot })
    const socket = connectProgress((event) => {
      const progress = scanProgressOf(event, id)
      if (progress) dispatch({ type: 'scanProbe', id, slot, ...progress })
    })
    const { kubeconfig, context, release, namespace, chart, chartVersion } = scanKey
    let sent = false
    // The server keeps no replay of progress events, so the request waits for the socket; a broken socket never blocks it.
    const send = () => {
      if (sent || controller.signal.aborted) return
      sent = true
      fetchScan({ kubeconfig, context, release, namespace, chart, version: chartVersion, id }, controller.signal)
        .then(
          (result) => dispatch({ type: 'scanFinished', id, result, slot }),
          (err: Error) => dispatch(controller.signal.aborted ? { type: 'scanAborted', id, slot } : { type: 'scanFailed', id, error: err.message, slot }),
        )
        .finally(() => socket.close())
    }
    if (socket.readyState === WebSocket.OPEN) send()
    for (const type of SOCKET_READY_EVENTS) socket.addEventListener(type, send, { once: true })
    return () => {
      controller.abort()
      socket.close()
      // An unsent request has no rejection to report the abort, so the scan would stay `scanning` for good.
      if (!sent) dispatch({ type: 'scanAborted', id, slot })
    }
  }, [keyText, round, slot, auto, dispatch])

  return () => setRound((r) => r + 1)
}
