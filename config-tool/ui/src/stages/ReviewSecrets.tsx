/** S7 Review's Secrets section: every Secret the values reference, badged by who creates it. */
import { SECRET_CREATOR_JOB, type RequiredSecret } from '../api/render'
import { secretLine } from './egressText'
import { CHART_CREATES, CHART_CREATES_HINT, SECRETS_HINT, SECRETS_SECTION, USER_CREATES } from './secretsText'

/** The section, rendered only when the values reference a Secret. */
export function ReviewSecrets({ secrets }: { secrets: readonly RequiredSecret[] }) {
  if (secrets.length === 0) return null
  return (
    <div className="panel">
      <h3>{SECRETS_SECTION}</h3>
      <p className="hint">{SECRETS_HINT}</p>
      <ul>
        {secrets.map((s) => (
          <li key={s.name}>
            {secretLine(s.namespace, s.name, s.keys, s.purpose)}{' '}
            {s.createdBy === SECRET_CREATOR_JOB ? (
              <span className="badge" title={CHART_CREATES_HINT}>
                {CHART_CREATES}
              </span>
            ) : (
              <span className="badge">{USER_CREATES}</span>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}
