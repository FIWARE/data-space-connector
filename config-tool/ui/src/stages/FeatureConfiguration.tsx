/** Review's *Feature configuration* section: each Stage 6 page with its status, so an untouched feature reads *using defaults*. */
import { currentPages, pageTitle } from '../state/configuration'
import { useStore } from '../state/context'
import { answeredText, configureLabel, inheritedText, keptFromFileText, missingText, overriddenText, REVIEW_HEADING, REVIEW_NO_PAGES, statusText, underivedText } from './configurationText'

/** One line per page in dependency order, linking it; left out until the server listed the pages. */
export function FeatureConfiguration() {
  const { state, dispatch } = useStore()
  if (!state.pages) return null
  const pages = currentPages(state.pages, state.questions, state.answers.values)
  const labels = new Map((state.questions ?? []).flatMap((f) => f.questions.map((q) => [q.answerId, q.label] as const)))
  const named = (ids: readonly string[]) => ids.map((id) => labels.get(id) ?? id)
  return (
    <div className="panel">
      <h3>{REVIEW_HEADING}</h3>
      {pages.length === 0 ? (
        <p className="hint">{REVIEW_NO_PAGES}</p>
      ) : (
        <ul className="pages-review">
          {pages.map((page) => {
            const title = pageTitle(state.questions, page.feature)
            const lines = [
              page.missing.length > 0 && missingText(named(page.missing)),
              page.answered.length > 0 && answeredText(named(page.answered)),
              page.inherited.length > 0 && inheritedText(named(page.inherited)),
              page.overridden.length > 0 && overriddenText(named(page.overridden)),
              page.kept.length > 0 && keptFromFileText(named(page.kept)),
              page.underived.length > 0 && underivedText(named(page.underived)),
            ].filter((line): line is string => typeof line === 'string')
            return (
              <li key={page.feature}>
                <span>{title}</span> <span className="badge">{statusText(page.status)}</span>{' '}
                <button type="button" className="link" aria-label={configureLabel(title)} onClick={() => dispatch({ type: 'showPage', feature: page.feature })}>
                  go ↗
                </button>
                {lines.map((line) => (
                  <p key={line} className="hint">
                    {line}
                  </p>
                ))}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
