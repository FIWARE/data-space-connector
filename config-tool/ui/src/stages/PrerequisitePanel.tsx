/** A missing cluster-wide prerequisite: the upstream chart and the exact commands to install it once (ADR 0029). */
import { useRef } from 'react'
import type { Prerequisite } from '../api/prerequisites'
import { CopyButton } from '../chrome/CopyButton'
import { repositoryDocUrl } from '../links'
import {
  pinnedVersionText,
  PREREQUISITE_COPY,
  PREREQUISITE_DOC_LINK,
  PREREQUISITE_NEVER_RUNS,
  PREREQUISITE_RUN,
  prerequisiteHeading,
  prerequisiteReasonText,
} from './infrastructureText'

/** Shows the commands with a copy button. *Run this for me* appears only with `onRun`, which iteration 1 never passes. */
export function PrerequisitePanel({ prerequisite: p, onRun }: { prerequisite: Prerequisite; onRun?: (p: Prerequisite) => void }) {
  const code = useRef<HTMLElement>(null)
  const headingId = `prerequisite-${p.dependency}-heading`
  const commands = p.commands.join('\n')
  return (
    <section className="prerequisite" aria-labelledby={headingId}>
      <h3 id={headingId}>{prerequisiteHeading(p.title)}</h3>
      <p className="hint">{prerequisiteReasonText(p.reason)}</p>
      <p>
        <a href={p.install.repoURL} target="_blank" rel="noreferrer">
          {p.install.repo}/{p.install.chart}
        </a>{' '}
        {pinnedVersionText(p.install.version)}
      </p>
      <pre>
        <code ref={code}>{commands}</code>
      </pre>
      <CopyButton text={commands} select={code} label={PREREQUISITE_COPY} />
      {onRun && (
        <button type="button" onClick={() => onRun(p)}>
          {PREREQUISITE_RUN}
        </button>
      )}
      <p className="hint">
        {p.install.why}{' '}
        <a href={repositoryDocUrl(p.install.doc)} target="_blank" rel="noreferrer">
          {PREREQUISITE_DOC_LINK}
        </a>
      </p>
      <p className="hint" role="note">
        {PREREQUISITE_NEVER_RUNS}
      </p>
    </section>
  )
}
