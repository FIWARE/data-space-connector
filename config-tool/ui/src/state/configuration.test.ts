import { describe, expect, it } from 'vitest'
import { PageStatus, type FeatureQuestions, type Page, type Question, type QuestionType } from '../api/configuration'
import type { AnswerValue } from './answers'
import {
  checkQuestion,
  currentPage,
  MAX_STRING_LIST_ITEMS,
  MSG_INTEGER,
  MSG_NUMBER,
  MSG_POD_SELECTORS,
  MSG_STRING_LIST,
  MSG_STRING_LIST_LENGTH,
  msgEntry,
  msgMinimum,
  msgSelectorLabels,
  msgSelectorNamespace,
  msgSelectorShape,
  needsConfiguration,
  neighbourPage,
  shownPage,
  withoutInvalidQuestions,
} from './configuration'
import { MSG_DID, MSG_URL } from './foundations'
import { StageId } from './stageIds'

const MINIMUM = 1
const SELECTOR = { namespace: 'consent-authority', podLabels: { 'app.kubernetes.io/name': 'contract-management' } }

function question(type: QuestionType, extra: Partial<Question> = {}): Question {
  return {
    answerId: `obs.tracing.${type}`,
    id: type,
    label: type,
    help: '',
    type,
    options: [],
    default: null,
    minimum: null,
    required: false,
    docs: '',
    renders: [],
    inheritsFrom: null,
    ...extra,
  }
}

const REQUIRED = question('string', { answerId: 'obs.tracing.endpoint', required: true })
const OPTIONAL = question('number', { answerId: 'obs.tracing.ratio' })
const FEATURES: FeatureQuestions[] = [{ feature: 'obs.tracing', title: 'Tracing', summary: '', docs: '', keys: [], questions: [REQUIRED, OPTIONAL] }]
const PAGE: Page = {
  feature: 'obs.tracing',
  questions: [REQUIRED.answerId, OPTIONAL.answerId],
  answered: [],
  kept: [],
  underived: [],
  inherited: [],
  overridden: [],
  missing: [REQUIRED.answerId],
  status: PageStatus.Incomplete,
}

function page(feature: string): Page {
  return { ...PAGE, feature }
}

describe('state/configuration', () => {
  it.each<[string, Question, AnswerValue, string | undefined]>([
    ['a number', question('number'), 0.5, undefined],
    ['a string as a number', question('number'), '1', MSG_NUMBER],
    ['a number below its minimum', question('number', { minimum: MINIMUM }), 0, msgMinimum(MINIMUM)],
    ['a whole integer', question('integer'), 3, undefined],
    ['a fraction as an integer', question('integer'), 1.5, MSG_INTEGER],
    ['a list of strings', question('stringList'), ['a', 'b'], undefined],
    ['a string as a list', question('stringList'), 'a', MSG_STRING_LIST],
    ['an empty entry', question('stringList'), ['a', ''], msgEntry(1)],
    ['an entry with a line break', question('stringList'), ['a', 'b\nc'], msgEntry(1)],
    ['too many entries', question('stringList'), Array.from({ length: MAX_STRING_LIST_ITEMS + 1 }, () => 'a'), MSG_STRING_LIST_LENGTH],
    ['a bool', question('bool'), true, undefined],
    ['an offered option', question('enum', { options: [{ value: 'a', label: 'A', note: '' }] }), 'a', undefined],
    ['a Secret name', question('secretRef'), 'otlp-headers', undefined],
    ['a URL', question('url'), 'http://data-service-scorpio:9090', undefined],
    ['a URL with user info', question('url'), 'http://user:password@broker:9090', MSG_URL],
    ['a DID', question('did'), 'did:web:dataspace-authority.org', undefined],
    ['a host as a DID', question('did'), 'dataspace-authority.org', MSG_DID],
    ['pod selectors', question('podSelectors'), [SELECTOR, { namespace: 'monitoring', podLabels: { app: 'prometheus', tier: '' } }], undefined],
    ['a string as pod selectors', question('podSelectors'), 'consent-authority', MSG_POD_SELECTORS],
    ['a selector with an extra key', question('podSelectors'), [{ ...SELECTOR, extra: 'x' } as unknown as typeof SELECTOR], msgSelectorShape(0)],
    ['an upper-case namespace', question('podSelectors'), [SELECTOR, { ...SELECTOR, namespace: 'Consent' }], msgSelectorNamespace(1)],
    ['a selector without labels', question('podSelectors'), [{ ...SELECTOR, podLabels: {} }], msgSelectorLabels(0)],
    ['an invalid label value', question('podSelectors'), [{ ...SELECTOR, podLabels: { app: 'a b' } }], msgSelectorLabels(0)],
    ['too many selectors', question('podSelectors'), Array.from({ length: MAX_STRING_LIST_ITEMS + 1 }, () => SELECTOR), MSG_STRING_LIST_LENGTH],
  ])('checks %s', (_, q, value, want) => {
    expect(checkQuestion(q, value)).toBe(want)
  })

  it('drops only the question answers with a format error', () => {
    const values = { 'domain.base': 'example.org', [OPTIONAL.answerId]: 'x', [REQUIRED.answerId]: 'otel:4317' }
    expect(withoutInvalidQuestions(values, FEATURES)).toEqual({ 'domain.base': 'example.org', [REQUIRED.answerId]: 'otel:4317' })
  })

  it.each<[string, Page, Record<string, AnswerValue>, Partial<Page>, boolean]>([
    ['a missing required answer', PAGE, {}, { status: PageStatus.Incomplete, missing: [REQUIRED.answerId] }, true],
    ['an answered required question', PAGE, { [REQUIRED.answerId]: 'otel:4317' }, { status: PageStatus.Configured, answered: [REQUIRED.answerId] }, false],
    ['an answer with a format error', PAGE, { [REQUIRED.answerId]: 'otel:4317', [OPTIONAL.answerId]: 'x' }, { answered: [REQUIRED.answerId] }, false],
    ['a kept required question', { ...PAGE, kept: [REQUIRED.answerId] }, {}, { status: PageStatus.Configured, missing: [] }, false],
    ['an underived question answered here', { ...PAGE, underived: [OPTIONAL.answerId] }, { [OPTIONAL.answerId]: 1 }, { underived: [] }, true],
    ['a page without required questions', { ...PAGE, questions: [OPTIONAL.answerId] }, {}, { status: PageStatus.Defaults, missing: [] }, true],
  ])('re-judges a page with %s', (_, base, values, want, needs) => {
    const got = currentPage(base, FEATURES, values)
    expect(got).toMatchObject(want)
    expect(needsConfiguration(got)).toBe(needs)
  })

  describe('an inherited question', () => {
    const INHERITING = question('string', { answerId: 'obs.tracing.host', required: true, inheritsFrom: { id: 'host.statusList', label: 'Status list host', stage: StageId.Foundations } })
    const INHERITING_FEATURES: FeatureQuestions[] = FEATURES.map((f) => ({ ...f, questions: [INHERITING] }))
    const INHERITING_PAGE: Page = { ...PAGE, questions: [INHERITING.answerId], inherited: [INHERITING.answerId], missing: [] }

    it.each<[string, Page, Record<string, AnswerValue>, Partial<Page>]>([
      ['that follows its source', INHERITING_PAGE, {}, { inherited: [INHERITING.answerId], overridden: [], missing: [] }],
      ['once overridden', INHERITING_PAGE, { [INHERITING.answerId]: 'own.example.org' }, { inherited: [], overridden: [INHERITING.answerId], answered: [INHERITING.answerId] }],
      ['after a reset of an override the server listed', { ...INHERITING_PAGE, inherited: [], overridden: [INHERITING.answerId] }, {}, { inherited: [INHERITING.answerId], overridden: [] }],
      ['whose source does not resolve', { ...INHERITING_PAGE, inherited: [] }, {}, { inherited: [], missing: [INHERITING.answerId] }],
    ])('re-judges a page %s', (_, base, values, want) => {
      expect(currentPage(base, INHERITING_FEATURES, values)).toMatchObject(want)
    })
  })

  it('never counts a page without questions as needing configuration', () => {
    expect(needsConfiguration({ ...PAGE, questions: [], missing: [], status: PageStatus.Defaults })).toBe(false)
  })

  it.each<[string, string | undefined, number, string | undefined]>([
    ['the first page without a choice', undefined, 0, 'a'],
    ['the first page for a gone choice', 'gone', 0, 'a'],
    ['the next page', 'a', 1, 'b'],
    ['the previous page', 'b', -1, 'a'],
    ['nothing past the end', 'c', 1, undefined],
    ['nothing before the start', 'a', -1, undefined],
  ])('walks to %s', (_, chosen, offset, want) => {
    const pages = [page('a'), page('b'), page('c')]
    const got = offset === 0 ? shownPage(pages, chosen) : neighbourPage(pages, chosen, offset)
    expect(got?.feature).toBe(want)
  })
})
