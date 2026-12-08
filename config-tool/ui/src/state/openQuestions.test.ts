import { describe, expect, it } from 'vitest'
import { PageStatus, type FeatureQuestions, type Page, type Question } from '../api/configuration'
import { emptyAnswers, Environment, TargetType, type Target } from './answers'
import { configurationIssues, FIELD_IDS, fieldStage, openQuestions, ROLE_QUESTION, roleIssues, sourceFieldId, targetIssues, type FieldId, type QuestionId } from './openQuestions'
import { initialState, type AppState } from './reducer'
import { StageId } from './stageIds'

const VALID: Target = {
  ...emptyAnswers().target,
  type: TargetType.File,
  namespace: 'provider',
  releaseName: 'provider',
  chartVersion: '10.16.0',
  environment: Environment.Development,
}

const PICKED = 'provider'

function stateOf(change: Partial<Target>, open: readonly FieldId[] = []): AppState {
  return { ...initialState, answers: { infrastructure: {}, values: {}, role: PICKED, features: {}, target: { ...VALID, ...change } }, open }
}

function withRole(state: AppState, role: string | undefined): AppState {
  return { ...state, answers: { ...state.answers, role } }
}

describe('openQuestions', () => {
  it.each<[string, Partial<Target>, FieldId[], [QuestionId, boolean][]]>([
    ['nothing open', {}, [], []],
    ['unanswered only', { namespace: '' }, [], [['target.namespace', false]]],
    ['marked only', {}, ['target.namespace'], [['target.namespace', true]]],
    ['unanswered and marked, counted once', { namespace: '' }, ['target.namespace'], [['target.namespace', true]]],
    ['a marked cluster field on a file target', {}, ['target.context'], []],
    ['a marked cluster field on a cluster target', { type: TargetType.Cluster, context: 'dev' }, ['target.context'], [['target.context', true]]],
    [
      'several, in screen order',
      { environment: '', releaseName: '' },
      ['target.type', 'target.releaseName'],
      [
        ['target.type', true],
        ['target.releaseName', true],
        ['target.environment', false],
      ],
    ],
  ])('%s', (_name, change, open, want) => {
    expect(openQuestions(stateOf(change, open)).map((q) => [q.field, q.marked])).toEqual(want)
  })

  it('names the stage and label of each question', () => {
    expect(openQuestions(withRole(stateOf({ chartVersion: '' }), undefined))).toEqual([
      { field: 'target.chartVersion', stage: StageId.Target, label: 'Chart version', marked: false },
      { field: ROLE_QUESTION, stage: StageId.Role, label: 'Role', marked: false },
    ])
  })

  it('asks the role on the Role stage', () => {
    expect(fieldStage(ROLE_QUESTION)).toBe(StageId.Role)
  })

  it.each(FIELD_IDS)('asks %s on the Target stage', (id) => {
    expect(fieldStage(id)).toBe(StageId.Target)
  })
})

describe('sourceFieldId', () => {
  it.each([
    ['target.environment', 'target.environment'],
    ['target.release', 'target.releaseName'],
    ['target.namespace', 'target.namespace'],
    ['infra.postgres.mode', 'infrastructure.postgres'],
    ['infra.postgres.host.scorpio', 'infrastructure.postgres.host.scorpio'],
    ['host.statusList', 'answers.host.statusList'],
  ])('maps %s to %s', (id, field) => {
    expect(sourceFieldId(id)).toBe(field)
  })
})

describe('targetIssues', () => {
  it.each<[string, Partial<Target>, FieldId[], number, number]>([
    ['complete', {}, [], 0, 0],
    ['empty', emptyAnswers().target, [], 0, 5],
    ['invalid', { namespace: 'Bad_NS', releaseName: '1abc' }, [], 2, 0],
    ['marked empty, open and no error', { namespace: '' }, ['target.namespace'], 0, 1],
    ['marked with a format error, both', { namespace: 'Prod_NS' }, ['target.namespace'], 1, 1],
  ])('counts %s inputs', (_name, change, open, errors, openCount) => {
    expect(targetIssues(stateOf(change, open))).toEqual({ warnings: 0, errors, open: openCount })
  })
})

describe('roleIssues', () => {
  it.each<[string, string | undefined, number]>([
    ['no role', undefined, 1],
    ['a picked role', PICKED, 0],
  ])('counts %s as %i open questions', (_name, role, open) => {
    expect(roleIssues(withRole(stateOf({}), role))).toEqual({ warnings: 0, errors: 0, open })
  })
})

describe('configurationIssues', () => {
  const RATIO = 'obs.tracing.ratio'
  const RATIO_QUESTION: Question = { answerId: RATIO, id: 'ratio', label: 'Ratio', help: '', type: 'number', options: [], default: null, minimum: null, required: false, docs: '', renders: [], inheritsFrom: null }
  const TRACING: FeatureQuestions = {
    feature: 'obs.tracing',
    title: 'Tracing',
    summary: '',
    docs: '',
    keys: [],
    questions: [RATIO_QUESTION],
  }
  const PAGE: Page = { feature: TRACING.feature, questions: [RATIO], answered: [RATIO], kept: [], underived: [], inherited: [], overridden: [], missing: [], status: PageStatus.Configured }

  it.each<[string, readonly Page[] | undefined, number]>([
    ['on a page', [PAGE], 1],
    ['of a feature without a page', [], 0],
    ['before the pages are known', undefined, 0],
  ])('counts a format error %s', (_, pages, errors) => {
    const state: AppState = { ...stateOf({}), questions: [TRACING], pages }
    expect(configurationIssues({ ...state, answers: { ...state.answers, values: { [RATIO]: 'many' } } }).errors).toBe(errors)
  })

  it.each<[string, readonly Page[] | undefined, number]>([
    ['on a page', [PAGE], 1],
    ['of a feature without a page', [], 0],
    ['before the pages are known', undefined, 1],
  ])('counts a marked question %s', (_, pages, open) => {
    const state: AppState = { ...stateOf({}, [`answers.${RATIO}`]), questions: [TRACING], pages }
    expect(configurationIssues(state).open).toBe(open)
    expect(openQuestions(state).filter((q) => q.field === `answers.${RATIO}`)).toHaveLength(open)
  })

  it('lists Stage 6 after Stage 4, by page and declared question order', () => {
    const SAMPLER = 'obs.tracing.sampler'
    const STORE = 'obs.traceStore.retention'
    const ask = (answerId: string, required: boolean): Question => ({ ...RATIO_QUESTION, answerId, id: answerId, label: answerId, type: 'string', required })
    const tracing: FeatureQuestions = { ...TRACING, questions: [ask(SAMPLER, true), ask(RATIO, false)] }
    const store: FeatureQuestions = { ...TRACING, feature: 'obs.traceStore', questions: [ask(STORE, false)] }
    const page = (f: FeatureQuestions): Page => ({ ...PAGE, feature: f.feature, questions: f.questions.map((q) => q.answerId), answered: [] })
    const open: FieldId[] = [`answers.${STORE}`, `answers.${RATIO}`, 'answers.domain.base', 'infrastructure.postgres.host']
    const state: AppState = { ...stateOf({}, open), questions: [tracing, store], pages: [page(tracing), page(store)] }
    expect(openQuestions(state).map((q) => [q.field, q.stage])).toEqual([
      ['answers.domain.base', StageId.Foundations],
      ['infrastructure.postgres.host', StageId.Infrastructure],
      [`answers.${SAMPLER}`, StageId.Configuration],
      [`answers.${RATIO}`, StageId.Configuration],
      [`answers.${STORE}`, StageId.Configuration],
    ])
  })
})
