/** The footer: validation counters and Back/Next through the rail order. */
import { neighbour, type StageDef } from '../stages'
import { neighbourPage, pageTitle } from '../state/configuration'
import { countIssues } from '../state/issues'
import { useStore } from '../state/context'
import type { Action, AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'

const PREVIOUS = -1
const NEXT = 1

/** Where Back or Next leads: its label and the action that goes there. */
interface Step {
  label: string
  action: Action
}

// Within Stage 6 the walk visits each page before leaving the stage, and entering it lands on the near end.
function step(state: AppState, stages: readonly StageDef[], offset: number): Step | undefined {
  const pages = state.pages ?? []
  if (state.stage === StageId.Configuration) {
    const page = neighbourPage(pages, state.configurationPage, offset)
    if (page) return { label: pageTitle(state.questions, page.feature), action: { type: 'showPage', feature: page.feature } }
  }
  const stage = neighbour(stages, state.stage, offset)
  if (!stage) return undefined
  const entry = stage.id === StageId.Configuration ? pages.at(offset === NEXT ? 0 : -1) : undefined
  return { label: stage.label, action: entry ? { type: 'showPage', feature: entry.feature } : { type: 'goTo', stage: stage.id } }
}

/** Footer of the chrome. */
export function Footer({ stages }: { stages: readonly StageDef[] }) {
  const { state, dispatch } = useStore()
  const { warnings, errors, open } = countIssues(state, stages)
  const back = step(state, stages, PREVIOUS)
  const next = step(state, stages, NEXT)
  return (
    <footer className="bar">
      <span className="counts" aria-label="Validation">
        <span className={warnings > 0 ? 'has-warnings' : undefined}>⚠ {warnings} warnings</span>
        <span className={errors > 0 ? 'has-errors' : undefined}>✖ {errors} errors</span>
        <span>○ {open} open questions</span>
      </span>
      <span className="spacer" />
      <button type="button" className="sec" disabled={!back} onClick={() => back && dispatch(back.action)}>
        Back
      </button>
      <button type="button" className="primary" disabled={!next} onClick={() => next && dispatch(next.action)}>
        {next ? `Next: ${next.label}` : 'Next'}
      </button>
    </footer>
  )
}
