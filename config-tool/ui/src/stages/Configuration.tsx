/** Stage 6: one page per enabled feature, its questions in declared order (ADR 0044). */
import { useEffect } from 'react'
import { repositoryDocUrl } from '../links'
import { currentPage, shownPage } from '../state/configuration'
import { useStore } from '../state/context'
import { fieldElementId, fieldStage } from '../state/openQuestions'
import { StageId } from '../state/stageIds'
import {
  chartKeysText,
  CONFIGURATION_HEADING,
  GUIDE_LINK,
  LOADING_TEXT,
  NO_PAGES_LINK,
  NO_PAGES_TEXT,
  NO_QUESTIONS_TEXT,
  pagesErrorText,
} from './configurationText'
import { Advanced } from './Advanced'
import { QuestionField } from './QuestionField'
import { OWN_POINTER } from './servicesText'

/** The page of the feature the rail or footer picked, or the first. */
export function Configuration() {
  const { state, dispatch } = useStore()
  const listed = shownPage(state.pages, state.configurationPage)
  const feature = listed && state.questions?.find((f) => f.feature === listed.feature)
  const page = listed && currentPage(listed, state.questions, state.answers.values)

  // A Review link may arrive before the pages, so the field is focused once its input exists.
  useEffect(() => {
    if (!state.focus || fieldStage(state.focus, state.questions) !== StageId.Configuration) return
    const input = document.getElementById(fieldElementId(state.focus))
    if (!input) return
    input.scrollIntoView({ block: 'center' })
    input.focus({ preventScroll: true })
    dispatch({ type: 'focusDone' })
  }, [state.focus, state.questions, page?.feature, dispatch])

  // A later refusal keeps the last pages on screen, so its message shows above them.
  const error = state.pagesError && (
    <p className="field-error" role="alert">
      {pagesErrorText(state.pagesError)}
    </p>
  )
  if (!state.pages || !state.questions) {
    return (
      <section>
        <h1>{CONFIGURATION_HEADING}</h1>
        {error || <p className="lede">{LOADING_TEXT}</p>}
      </section>
    )
  }
  if (!page) {
    return (
      <section>
        <h1>{CONFIGURATION_HEADING}</h1>
        {error}
        <p className="lede">
          {NO_PAGES_TEXT}{' '}
          <button type="button" className="link" onClick={() => dispatch({ type: 'goTo', stage: StageId.Features })}>
            {NO_PAGES_LINK}
          </button>
        </p>
      </section>
    )
  }
  const title = feature?.title ?? page.feature
  // The feature whose own services are rows of another page's table points there.
  const table = state.questions.find((f) => f.questions.some((q) => q.services?.ownFeature === page.feature))
  return (
    <section>
      <h1>{CONFIGURATION_HEADING}</h1>
      {error}
      <h2>{title}</h2>
      <p className="hint">
        {feature?.docs && (
          <a href={repositoryDocUrl(feature.docs)} target="_blank" rel="noreferrer">
            {GUIDE_LINK}
          </a>
        )}{' '}
        {feature && feature.keys.length > 0 && chartKeysText(feature.keys)}
      </p>
      {feature?.summary && <p className="lede">{feature.summary}</p>}
      {table && (
        <p className="note">
          {OWN_POINTER}{' '}
          <button type="button" className="link" onClick={() => dispatch({ type: 'showPage', feature: table.feature })}>
            {table.title}
          </button>
        </p>
      )}
      {feature && feature.questions.length > 0 ? (
        feature.questions.map((q) => <QuestionField key={q.answerId} question={q} page={page} />)
      ) : (
        <p>{NO_QUESTIONS_TEXT}</p>
      )}
      <Advanced key={page.feature} feature={page.feature} />
    </section>
  )
}
