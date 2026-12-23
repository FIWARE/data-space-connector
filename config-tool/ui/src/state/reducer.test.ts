import { describe, expect, it } from 'vitest'
import { VersionSource } from '../api/load'
import { toProfile, type Profile } from '../api/profile'
import type { RoleChange } from '../api/roles'
import { DetectAction, type ScanResult, type Suggestion } from '../api/scan'
import { CERT_MANAGER, FOUNDATIONS, MONGO, POSTGRES, REPORT, TRIAL } from '../test/api'
import { emptyAnswers, Environment, INFRA_SOURCE_DETECTED, TargetType, type InfraChoice } from './answers'
import { tirCheckOf, TIR_ADDRESS_ID, type TirCheck } from './dataspace'
import { initialState, reducer, type Action, type AppState } from './reducer'
import { ScanSlot, ScanStatus, type ScanKey } from './scan'
import { StageId } from './stageIds'

const KUBECONFIG = '/home/me/.kube/config'
const FILE = new File(['did:\n  enabled: true\n'], 'provider.yaml')

/** A session in the middle of a configuration: several stages seen, a context picked, answers given. */
const BUSY: AppState = {
  ...initialState,
  entered: true,
  stage: StageId.Features,
  visited: [StageId.Target, StageId.Role, StageId.Features],
  answers: { infrastructure: {}, values: {}, features: {}, target: { ...emptyAnswers().target, type: TargetType.Cluster, namespace: 'provider', chartVersion: '10.15.0', environment: Environment.Production } },
  session: { kubeconfig: KUBECONFIG, chosenContext: 'prod' },
  expert: true,
}

describe('reducer', () => {
  it('keeps the kubeconfig path but drops the context pick on a new configuration', () => {
    const state = { ...initialState, session: { kubeconfig: KUBECONFIG, chosenContext: 'prod' } }
    expect(reducer(state, { type: 'newConfiguration' }).session).toEqual({ kubeconfig: KUBECONFIG, chosenContext: undefined })
  })

  it('starts over on Review when a file is loaded', () => {
    const next = reducer(BUSY, { type: 'fileLoaded', report: REPORT, file: FILE })
    expect(next).toMatchObject({ entered: true, stage: StageId.Review, visited: [StageId.Review], expert: false, loaded: REPORT, loadedFile: FILE })
    expect(next.session).toEqual({ kubeconfig: KUBECONFIG, chosenContext: undefined })
    expect(next.answers).toEqual({ infrastructure: {}, values: { 'domain.base': 'example.org' }, features: {}, target: { ...emptyAnswers().target, chartVersion: REPORT.chartVersion } })
  })

  it('seeds only the foundation answers a loaded file derives, and saving keeps them', () => {
    const next = reducer(BUSY, { type: 'fileLoaded', report: REPORT, file: FILE })
    expect(next.answers.values).toEqual({ 'domain.base': 'example.org' })
    expect(next.answers.features).toEqual({})
    expect(toProfile({ ...next, foundations: FOUNDATIONS.foundations }).answers).toEqual({ 'domain.base': 'example.org' })
  })

  it.each([
    [VersionSource.Header, REPORT.chartVersion],
    [VersionSource.Latest, ''],
  ])('takes the chart version only from a header (%s)', (chartVersionFrom, expected) => {
    const report = { ...REPORT, chartVersionFrom }
    expect(reducer(initialState, { type: 'fileLoaded', report, file: FILE }).answers.target.chartVersion).toBe(expected)
  })

  it.each(['data-space-connector', 'trust-anchor'])('targets the chart the file was read against (%s)', (chart) => {
    const report = { ...REPORT, chart }
    expect(reducer(initialState, { type: 'fileLoaded', report, file: FILE }).answers.target.chart).toBe(chart)
  })

  it('forgets the loaded file on a new configuration', () => {
    const loaded = reducer(BUSY, { type: 'fileLoaded', report: REPORT, file: FILE })
    expect(reducer(loaded, { type: 'newConfiguration' })).toMatchObject({ loaded: undefined, loadedFile: undefined })
  })

  it('swaps only the report when the same file is re-read under another root and derives nothing new', () => {
    const loaded = { ...BUSY, stage: StageId.Review, loaded: REPORT, loadedFile: FILE }
    const rerooted = { ...REPORT, root: 'dsc', answers: REPORT.answers.filter((a) => a.stage !== StageId.Foundations) }
    const next = reducer(loaded, { type: 'rootChanged', report: rerooted, file: FILE })
    expect(next).toEqual({ ...loaded, loaded: rerooted })
    expect(next.answers).toBe(loaded.answers)
  })

  it.each([
    ['seeds a foundation answer the new root derives', {}, { 'domain.base': 'example.org' }],
    ['keeps an answer already given', { 'domain.base': 'given.org' }, { 'domain.base': 'given.org' }],
    ['adds it next to other answers', { 'did.value': 'did:key:z6Mk' }, { 'did.value': 'did:key:z6Mk', 'domain.base': 'example.org' }],
  ])('on a re-read under another root %s', (_, values: Record<string, string>, expected) => {
    const wrongRoot = { ...REPORT, answers: [] }
    const loaded = { ...BUSY, stage: StageId.Review, loaded: wrongRoot, loadedFile: FILE, answers: { ...BUSY.answers, values } }
    const rerooted = { ...REPORT, root: 'dsc' }
    const next = reducer(loaded, { type: 'rootChanged', report: rerooted, file: FILE })
    expect(next.answers.values).toEqual(expected)
    expect(next.answers.features).toBe(loaded.answers.features)
    expect(next.loaded).toBe(rerooted)
  })

  const SERVER_DOMAIN = 'identity.statuslist.serverDomain'
  const derivedReport = (derived: boolean) => ({
    ...REPORT,
    answers: [{ id: SERVER_DOMAIN, stage: StageId.Configuration, value: 'status.example.org', paths: [], from: 'owned' as const, derived }],
  })

  it.each([
    ['skips an entry flagged derived', true, {}],
    ['seeds the same entry unflagged', false, { [SERVER_DOMAIN]: 'status.example.org' }],
  ])('on a fresh load %s', (_, derived, expected) => {
    expect(reducer(BUSY, { type: 'fileLoaded', report: derivedReport(derived), file: FILE }).answers.values).toEqual(expected)
  })

  it.each([
    ['seeds a flagged entry that is not given', {}, { [SERVER_DOMAIN]: 'status.example.org' }],
    ['never overwrites a given one', { [SERVER_DOMAIN]: 'pinned.example.org' }, { [SERVER_DOMAIN]: 'pinned.example.org' }],
  ])('on a re-read under another root %s', (_, values: Record<string, string>, expected) => {
    const loaded = { ...BUSY, stage: StageId.Review, loaded: { ...REPORT, answers: [] }, loadedFile: FILE, answers: { ...BUSY.answers, values } }
    expect(reducer(loaded, { type: 'rootChanged', report: derivedReport(true), file: FILE }).answers.values).toEqual(expected)
  })

  it.each([
    ['another file was opened since', new File(['did: {}\n'], FILE.name)],
    ['the configuration was started over', undefined],
  ])('drops a re-read of a file that is no longer loaded (%s)', (_, loadedFile) => {
    const state = { ...BUSY, loaded: REPORT, loadedFile, rereading: true }
    expect(reducer(state, { type: 'rootChanged', report: { ...REPORT, root: 'dsc' }, file: FILE })).toEqual({ ...state, rereading: false })
  })

  it.each([
    ['a re-read answers', { type: 'rootChanged', report: REPORT, file: FILE } as const],
    ['a re-read fails', { type: 'rootRereadFailed' } as const],
  ])('marks a re-read in flight until %s', (_, end) => {
    const started = reducer({ ...BUSY, loaded: REPORT, loadedFile: FILE }, { type: 'rootRereadStarted' })
    expect(started.rereading).toBe(true)
    expect(reducer(started, end).rereading).toBe(false)
  })

  it('closes the Expert view on any stage jump', () => {
    const expert = reducer({ ...initialState, entered: true, loaded: REPORT }, { type: 'openExpert' })
    expect(expert.expert).toBe(true)
    expect(reducer(expert, { type: 'goTo', stage: StageId.Role }).expert).toBe(false)
  })

  it.each<[string, AppState['open'], AppState['open']]>([
    ['marks a field, keeping the ids sorted', ['target.type'], ['target.namespace', 'target.type']],
    ['unmarks a marked field', ['target.namespace', 'target.type'], ['target.type']],
  ])('%s and keeps its value', (_name, open, want) => {
    const next = reducer({ ...BUSY, open }, { type: 'toggleOpen', field: 'target.namespace' })
    expect(next.open).toEqual(want)
    expect(next.answers).toBe(BUSY.answers)
  })

  it('jumps to the stage of a focused field, closing the Expert view, until the stage is done with it', () => {
    const focused = reducer(BUSY, { type: 'focusField', field: 'target.namespace' })
    expect(focused).toMatchObject({ stage: StageId.Target, expert: false, focus: 'target.namespace' })
    expect(focused.visited).toEqual(BUSY.visited)
    expect(reducer(focused, { type: 'focusDone' }).focus).toBeUndefined()
  })

  it.each([
    ['a new configuration', { type: 'newConfiguration' } as const],
    ['a loaded file', { type: 'fileLoaded', report: REPORT, file: FILE } as const],
  ])('drops markers and focus on %s', (_name, action) => {
    const next = reducer({ ...BUSY, open: ['target.namespace'], focus: 'target.namespace' }, action)
    expect(next.open).toEqual([])
    expect(next.focus).toBeUndefined()
  })
})

const PROFILE_PATH = '/home/me/dsc/provider.dscprofile.yaml'
const SAVED_PROFILE: Profile = {
  format: 1,
  model: { chart: 'data-space-connector', version: '10.15.0', revision: 1 },
  target: BUSY.answers.target,
  answers: {},
  open: [{ field: 'target.namespace' }, { field: 'target.context' }],
  source: { file: REPORT.source, root: '', sha256: REPORT.sha256 },
  secrets: {},
}
const NOTES = ['provider.yaml changed since the profile was saved']

describe('reducer: profiles', () => {
  it('restores answers and markers exactly and lands on Review when a profile is opened', () => {
    const next = reducer(BUSY, { type: 'profileOpened', path: PROFILE_PATH, profile: SAVED_PROFILE, report: REPORT, notes: NOTES })
    expect(next).toMatchObject({ entered: true, stage: StageId.Review, visited: [StageId.Review], expert: false, loaded: REPORT, loadedFile: undefined })
    expect(next.answers).toEqual(BUSY.answers)
    expect(next.open).toEqual(['target.context', 'target.namespace'])
    expect(next).toMatchObject({ profilePath: PROFILE_PATH, profileModel: SAVED_PROFILE.model, profileNotes: NOTES })
    expect(next.session.chosenContext).toBeUndefined()
  })

  it('keeps the answers but records path and notes when a profile is saved', () => {
    const next = reducer(BUSY, { type: 'profileSaved', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: NOTES })
    expect(next).toEqual({ ...BUSY, profilePath: PROFILE_PATH, profileModel: SAVED_PROFILE.model, profileNotes: NOTES })
  })

  const opened = reducer(BUSY, { type: 'profileOpened', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: NOTES })
  const saved = reducer(BUSY, { type: 'profileSaved', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: NOTES })
  it.each<[string, AppState, Action]>([
    ['opened', opened, { type: 'newConfiguration' }],
    ['opened', opened, { type: 'fileLoaded', report: REPORT, file: FILE }],
    ['saved', saved, { type: 'newConfiguration' }],
    ['saved', saved, { type: 'fileLoaded', report: REPORT, file: FILE }],
  ])('forgets the %s profile on %o, so the next save asks for a path', (_, state, action) => {
    const next = reducer(state, action)
    expect(next.profilePath).toBeUndefined()
    expect(next.profileModel).toBeUndefined()
    expect(next.profileNotes).toBeUndefined()
  })
})

describe('reducer: generate', () => {
  const WRITTEN_SHA = 'b'.repeat(64)
  const WRITTEN: Profile = { ...SAVED_PROFILE, source: { file: 'values.yaml', root: '', sha256: WRITTEN_SHA } }
  const FRESH = { ...REPORT, source: 'values.yaml', sha256: WRITTEN_SHA }
  const HELD = ['identity.did.enabled']
  const loaded = { ...reducer(BUSY, { type: 'fileLoaded', report: REPORT, file: FILE }), profilePath: PROFILE_PATH, heldAnswers: HELD }
  const generated = (report?: typeof REPORT, heldAnswers?: string[], path = PROFILE_PATH) =>
    reducer(loaded, { type: 'valuesGenerated', path, profile: WRITTEN, sourceSha256: WRITTEN_SHA, report, heldAnswers })

  it.each<[string, AppState, AppState['loaded'], readonly string[] | undefined]>([
    ['takes the reopened report and its held answers', generated(FRESH, []), FRESH, []],
    ['takes newly held answers', generated(FRESH, HELD), FRESH, HELD],
    ['points the held report at the written file and keeps the held answers without a reopen', generated(), { ...REPORT, source: 'values.yaml', sha256: WRITTEN_SHA }, HELD],
  ])('%s', (_, next, wantLoaded, wantHeld) => {
    expect(next.loaded).toEqual(wantLoaded)
    expect(next.heldAnswers).toEqual(wantHeld)
    expect(next).toMatchObject({ loadedFile: undefined, overridesRevision: loaded.overridesRevision + 1, profileModel: WRITTEN.model, profilePath: PROFILE_PATH })
    expect(next.answers).toBe(loaded.answers)
  })

  it('adopts the profile a save-as into another directory wrote', () => {
    const elsewhere = '/elsewhere/provider.dscprofile.yaml'
    expect(generated(FRESH, [], elsewhere).profilePath).toBe(elsewhere)
  })
})

describe('reducer: trial', () => {
  const loaded = reducer(BUSY, { type: 'fileLoaded', report: REPORT, file: FILE })

  it('lands on Review with only Review visited, a development target and the trial held', () => {
    const next = reducer({ ...loaded, profilePath: PROFILE_PATH }, { type: 'trialStarted', trial: TRIAL })
    expect(next).toMatchObject({ entered: true, stage: StageId.Review, visited: [StageId.Review], expert: false, open: [], trial: TRIAL })
    expect(next.answers).toEqual({ infrastructure: {}, values: {}, features: {}, target: { ...emptyAnswers().target, environment: Environment.Development } })
    expect(next.loaded).toBeUndefined()
    expect(next.loadedFile).toBeUndefined()
    expect(next.profilePath).toBeUndefined()
    expect(next.session).toEqual({ kubeconfig: KUBECONFIG, chosenContext: undefined })
  })

  const trial = reducer(BUSY, { type: 'trialStarted', trial: TRIAL })
  it.each<Action>([
    { type: 'newConfiguration' },
    { type: 'fileLoaded', report: REPORT, file: FILE },
    { type: 'profileOpened', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: [] },
  ])('drops the trial on $type', (action) => {
    expect(reducer(trial, action).trial).toBeUndefined()
  })
})

describe('reducer: roles', () => {
  const DSC = 'data-space-connector'
  const TRUST_ANCHOR = 'trust-anchor'
  const DSC_MODEL = { chart: DSC, version: '10.16.0', revision: 3 }
  const TA_MODEL = { chart: TRUST_ANCHOR, version: '1.3.6', revision: 1 }
  const FEATURES = { 'data.scorpio': { enabled: false, source: 'loaded' }, 'identity.issuer': { enabled: true, source: 'preset' } } as const
  const SWITCH = { fromChart: DSC, fromVersion: '10.15.0', toChart: TRUST_ANCHOR, droppedChoices: [], carriedAnswers: [], droppedAnswers: [] }
  const PROVIDER: Profile = { ...SAVED_PROFILE, model: DSC_MODEL, role: 'provider', features: FEATURES }
  const OPERATOR: Profile = {
    ...SAVED_PROFILE,
    model: TA_MODEL,
    catalogue: DSC_MODEL,
    target: { ...BUSY.answers.target, chart: TRUST_ANCHOR, chartVersion: '' },
    role: 'operator',
    features: { 'ta.registry': { enabled: true, source: 'preset' } },
  }
  const provider = reducer(BUSY, { type: 'roleApplied', profile: PROVIDER, chartSwitch: null, change: null })
  const operator = reducer(BUSY, { type: 'roleApplied', profile: OPERATOR, chartSwitch: SWITCH, change: null })

  it('takes role, features and model from a preset that keeps the chart, without a notice', () => {
    expect(provider.answers).toEqual({ ...BUSY.answers, role: 'provider', features: FEATURES })
    expect(provider).toMatchObject({ profileModel: DSC_MODEL, profileCatalogue: undefined, versionOpen: false, chartSwitch: undefined })
  })

  it('takes the switched chart, the cleared version and the catalogue from a preset that switches the chart', () => {
    expect(operator.answers.target).toEqual({ ...BUSY.answers.target, chart: TRUST_ANCHOR, chartVersion: '' })
    expect(operator.answers).toMatchObject({ role: 'operator', features: OPERATOR.features })
    expect(operator).toMatchObject({ profileModel: TA_MODEL, profileCatalogue: DSC_MODEL, versionOpen: true, chartSwitch: SWITCH })
  })

  it('drops the notices on a stage jump', () => {
    const cleared = reducer(provider, { type: 'setTarget', target: { chart: TRUST_ANCHOR, chartVersion: '' } })
    expect(cleared.roleCleared).toBeDefined()
    expect(reducer(operator, { type: 'goTo', stage: StageId.Target }).chartSwitch).toBeUndefined()
    expect(reducer(cleared, { type: 'goTo', stage: StageId.Role }).roleCleared).toBeUndefined()
  })

  it.each<[string, AppState, string]>([
    ['provider', provider, DSC],
    ['operator', operator, TRUST_ANCHOR],
  ])('clears the %s role, its features and catalogue when the chart changes, naming them in a notice', (role, state, fromChart) => {
    const toChart = fromChart === DSC ? TRUST_ANCHOR : DSC
    const next = reducer(state, { type: 'setTarget', target: { chart: toChart, chartVersion: '' } })
    expect(next.answers).toMatchObject({ role: undefined, features: {} })
    expect(next.profileCatalogue).toBeUndefined()
    expect(next.roleCleared).toEqual({ role, fromChart, toChart })
  })

  it('names no cleared role when none was picked', () => {
    expect(reducer(BUSY, { type: 'setTarget', target: { chart: TRUST_ANCHOR } }).roleCleared).toBeUndefined()
  })

  it.each<[string, Partial<AppState['answers']['target']>]>([
    ['the version', { chartVersion: '10.16.0' }],
    ['the same chart', { chart: TRUST_ANCHOR }],
    ['the namespace', { namespace: 'other' }],
  ])('keeps role, features and catalogue when %s is set', (_name, change) => {
    const next = reducer(operator, { type: 'setTarget', target: change })
    expect(next.answers).toMatchObject({ role: 'operator', features: OPERATOR.features })
    expect(next.profileCatalogue).toEqual(DSC_MODEL)
    expect(next.roleCleared).toBeUndefined()
  })

  it('keeps the catalogue the server returns on save', () => {
    expect(reducer(BUSY, { type: 'profileSaved', path: PROFILE_PATH, profile: OPERATOR, notes: [] }).profileCatalogue).toEqual(DSC_MODEL)
  })

  it('restores role, features and catalogue when a profile is opened, and forgets the catalogue on a new configuration', () => {
    const opened = reducer(BUSY, { type: 'profileOpened', path: PROFILE_PATH, profile: OPERATOR, notes: [] })
    expect(opened.answers).toMatchObject({ role: 'operator', features: OPERATOR.features })
    expect(opened.profileCatalogue).toEqual(DSC_MODEL)
    expect(reducer(opened, { type: 'newConfiguration' })).toMatchObject({ profileCatalogue: undefined, answers: emptyAnswers() })
  })

  it.each<[string, Profile, boolean]>([
    ['a role without a version', OPERATOR, true],
    ['a role with a version', PROVIDER, false],
    ['no role and no version', { ...SAVED_PROFILE, target: { ...BUSY.answers.target, chartVersion: '' } }, false],
  ])('opening a profile with %s leaves the version open: %s', (_name, profile, open) => {
    expect(reducer(BUSY, { type: 'profileOpened', path: PROFILE_PATH, profile, notes: [] }).versionOpen).toBe(open)
  })

  it.each<[string, Action]>([
    ['a chosen version', { type: 'setTarget', target: { chartVersion: '1.3.6' } }],
    ['a chart change', { type: 'setTarget', target: { chart: DSC, chartVersion: '' } }],
    ['a loaded file', { type: 'fileLoaded', report: REPORT, file: FILE }],
    ['the trial', { type: 'trialStarted', trial: TRIAL }],
    ['a new configuration', { type: 'newConfiguration' }],
  ])('stops leaving the version open on %s', (_name, action) => {
    expect(reducer(operator, action).versionOpen).toBe(false)
  })

  it.each<[string, Action]>([
    ['an unrelated answer', { type: 'setTarget', target: { namespace: 'other' } }],
    ['a preset that keeps the chart', { type: 'roleApplied', profile: OPERATOR, chartSwitch: null, change: null }],
  ])('keeps the version open on %s', (_name, action) => {
    expect(reducer(operator, action).versionOpen).toBe(true)
  })

  const CHANGE: RoleChange = { fromRole: 'provider', toRole: 'operator', enabled: ['ta.registry'], disabled: [], kept: [], resolved: [] }
  const changed = reducer(provider, { type: 'roleApplied', profile: OPERATOR, chartSwitch: SWITCH, change: CHANGE })

  it('records a role change with its chart switch, and nothing for the first pick', () => {
    expect(provider.roleChanges).toEqual([])
    expect(changed.roleChanges).toEqual([{ change: CHANGE, chartSwitch: SWITCH }])
    const back = { ...CHANGE, fromRole: 'operator', toRole: 'provider' }
    const again = reducer(changed, { type: 'roleApplied', profile: PROVIDER, chartSwitch: null, change: back })
    expect(again.roleChanges).toEqual([{ change: CHANGE, chartSwitch: SWITCH }, { change: back, chartSwitch: null }])
  })

  it.each<[string, Action]>([
    ['a new configuration', { type: 'newConfiguration' }],
    ['an opened profile', { type: 'profileOpened', path: PROFILE_PATH, profile: PROVIDER, notes: [] }],
    ['a loaded file', { type: 'fileLoaded', report: REPORT, file: FILE }],
    ['the trial', { type: 'trialStarted', trial: TRIAL }],
  ])('forgets the role changes on %s', (_name, action) => {
    expect(reducer(changed, action).roleChanges).toEqual([])
  })

  it.each<[string, Action]>([
    ['a chart change', { type: 'setTarget', target: { chart: DSC, chartVersion: '' } }],
    ['a stage jump', { type: 'goTo', stage: StageId.Target }],
    ['a save', { type: 'profileSaved', path: PROFILE_PATH, profile: OPERATOR, notes: [] }],
  ])('keeps the role changes on %s', (_name, action) => {
    expect(reducer(changed, action).roleChanges).toEqual(changed.roleChanges)
  })

  it('replaces the features on a toggle and keeps role, target and model, which makes the saved profile stale', () => {
    const toggled = { ...FEATURES, 'identity.issuer': { enabled: false, source: 'user' } } as const
    const next = reducer(provider, { type: 'featuresChanged', features: toggled })
    expect(next.answers).toEqual({ ...provider.answers, features: toggled })
    expect(next.answers).not.toBe(provider.answers)
    expect(next).toMatchObject({ stage: provider.stage, profileModel: DSC_MODEL, chartSwitch: undefined })
  })
})

describe('reducer: foundation answers', () => {
  const ANSWERED: AppState = {
    ...BUSY,
    answers: { ...BUSY.answers, target: { ...BUSY.answers.target, chart: 'data-space-connector' }, values: { 'domain.base': 'example.org', 'host.verifier': 'v.example.org' } },
    open: ['answers.host.verifier', 'target.namespace'],
    foundations: FOUNDATIONS.foundations,
  }

  it('drops the answers, their markers and the foundations on a chart change, which the new chart may not declare', () => {
    const next = reducer(ANSWERED, { type: 'setTarget', target: { chart: 'trust-anchor', chartVersion: '' } })
    expect(next.answers.values).toEqual({})
    expect(next.open).toEqual(['target.namespace'])
    expect(next.foundations).toBeUndefined()
  })

  it('keeps answers, markers and foundations when the chart stays', () => {
    const next = reducer(ANSWERED, { type: 'setTarget', target: { namespace: 'other' } })
    expect(next.answers.values).toBe(ANSWERED.answers.values)
    expect(next.open).toBe(ANSWERED.open)
    expect(next.foundations).toBe(ANSWERED.foundations)
  })

  it('drops the answers and markers neither the loaded foundations nor the questions declare', () => {
    const next = reducer(ANSWERED, { type: 'foundationsLoaded', foundations: FOUNDATIONS.foundations, questions: [] })
    expect(next.answers.values).toEqual({ 'domain.base': 'example.org' })
    expect(next.open).toEqual(['target.namespace'])
  })

  it('keeps every answer while the questions are unknown, since any may be a question answer', () => {
    const next = reducer(ANSWERED, { type: 'foundationsLoaded', foundations: FOUNDATIONS.foundations })
    expect(next.answers.values).toBe(ANSWERED.answers.values)
  })

  it('keeps the answers object when the loaded foundations declare every answer, so the saved profile stays current', () => {
    const declared = { ...ANSWERED, answers: { ...ANSWERED.answers, values: { 'domain.base': 'example.org' } }, open: ['answers.domain.base'] as AppState['open'] }
    const next = reducer(declared, { type: 'foundationsLoaded', foundations: FOUNDATIONS.foundations })
    expect(next.answers).toBe(declared.answers)
    expect(next.open).toBe(declared.open)
  })

  it('takes the carried answers on a chart switch and drops the markers of the dropped ones', () => {
    const carried: Profile = { ...SAVED_PROFILE, target: { ...SAVED_PROFILE.target, chart: 'trust-anchor' }, role: 'operator', answers: { 'domain.base': 'example.org' } }
    const chartSwitch = {
      fromChart: 'data-space-connector',
      fromVersion: '10.16.0',
      toChart: 'trust-anchor',
      droppedChoices: [],
      carriedAnswers: ['domain.base'],
      droppedAnswers: ['host.verifier'],
    }
    const next = reducer(ANSWERED, { type: 'roleApplied', profile: carried, chartSwitch, change: null })
    expect(next.answers.values).toEqual({ 'domain.base': 'example.org' })
    expect(next.open).toEqual(['target.namespace'])
    expect(next.foundations).toBeUndefined()
  })

  it('keeps an answer still being typed on a preset that keeps the chart, which the request left out', () => {
    const typing = { ...ANSWERED, answers: { ...ANSWERED.answers, values: { 'domain.base': 'example' } } }
    const preset: Profile = { ...SAVED_PROFILE, target: { ...SAVED_PROFILE.target, chart: 'data-space-connector' }, role: 'provider', answers: {} }
    const next = reducer(typing, { type: 'roleApplied', profile: preset, chartSwitch: null, change: null })
    expect(next.answers.values).toBe(typing.answers.values)
    expect(next.open).toEqual(typing.open)
    expect(next.foundations).toBe(typing.foundations)
  })

  it.each<Action>([{ type: 'newConfiguration' }, { type: 'fileLoaded', report: REPORT, file: FILE }])('forgets the foundations on $type', (action) => {
    expect(reducer(ANSWERED, action).foundations).toBeUndefined()
  })
})

describe('reducer: TIR check', () => {
  const TIR = 'https://tir.example.org/'
  const CHECKED: TirCheck = { address: TIR, outcome: 'reachable', detail: 'HTTP 200' }
  const withAddress: AppState = { ...initialState, answers: { ...initialState.answers, values: { [TIR_ADDRESS_ID]: TIR } } }
  const checked = reducer(withAddress, { type: 'tirChecked', check: CHECKED })

  it('is skipped while an address is set and no check ran, and absent without an address', () => {
    expect(tirCheckOf(initialState)).toBeUndefined()
    expect(tirCheckOf(withAddress)).toEqual({ address: TIR, outcome: 'skipped' })
  })

  it('records a check for the current address', () => {
    expect(tirCheckOf(checked)).toEqual(CHECKED)
  })

  it.each<[string, string]>([
    ['a changed address', `${TIR}v2`],
    ['a cleared address', ''],
  ])('resets to skipped on %s', (_name, value) => {
    const next = reducer(checked, { type: 'setAnswer', id: TIR_ADDRESS_ID, value })
    expect(next.tirCheck).toBeUndefined()
    expect(tirCheckOf(next)).toEqual(value === '' ? undefined : { address: value, outcome: 'skipped' })
  })

  it('keeps the check when another answer or the same address is set', () => {
    expect(reducer(checked, { type: 'setAnswer', id: 'domain.base', value: 'example.org' }).tirCheck).toBe(CHECKED)
    expect(reducer(checked, { type: 'setAnswer', id: TIR_ADDRESS_ID, value: TIR }).tirCheck).toBe(CHECKED)
  })

  it.each<[string, Action]>([
    ['a new configuration', { type: 'newConfiguration' }],
    ['an opened profile', { type: 'profileOpened', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: [] }],
    ['a loaded file', { type: 'fileLoaded', report: REPORT, file: FILE }],
  ])('forgets the check on %s', (_name, action) => {
    expect(reducer(checked, action).tirCheck).toBeUndefined()
  })

  it('stores a list answer and drops an empty one', () => {
    const types = [{ type: 'MembershipCredential' }]
    const set = reducer(initialState, { type: 'setAnswer', id: 'dataspace.credentialTypes', value: types })
    expect(set.answers.values['dataspace.credentialTypes']).toEqual(types)
    expect(reducer(set, { type: 'setAnswer', id: 'dataspace.credentialTypes', value: [] }).answers.values).toEqual({})
  })
})

describe('reducer: cluster detection', () => {
  const DETECTED = INFRA_SOURCE_DETECTED
  const SET_CLUSTER: Suggestion = { action: DetectAction.Set, mode: 'cluster', answers: { issuer: 'a' }, options: { issuer: ['a'] }, probe: 'certManager' }
  const SET_TWO: Suggestion = { action: DetectAction.Set, mode: 'cluster', options: { issuer: ['b', 'c'] }, probe: 'certManager' }
  const SET_OWN: Suggestion = { action: DetectAction.Set, mode: 'bundled', probe: 'certManager' }
  const CLEAR: Suggestion = { action: DetectAction.Clear, probe: 'certManager' }
  const KEEP: Suggestion = { action: DetectAction.Keep, probe: 'certManager' }
  const DETECTED_A: InfraChoice = { mode: 'cluster', source: DETECTED, answers: { issuer: 'a' } }
  const USER: InfraChoice = { mode: 'external', answers: {} }
  const KEY: ScanKey = { kubeconfig: KUBECONFIG, context: 'kind-a', release: 'provider', namespace: 'provider', chart: 'data-space-connector', chartVersion: '10.16.0' }
  const RESULT: ScanResult = { reachable: true, context: 'kind-a', probes: [], suggestions: {} }
  const SCANNED: AppState = {
    ...BUSY,
    dependencies: [CERT_MANAGER, POSTGRES, MONGO],
    answers: {
      ...BUSY.answers,
      role: 'provider',
      features: { 'market.local': { enabled: false, source: 'preset' } },
      target: { ...BUSY.answers.target, context: 'kind-a', releaseName: 'provider', chart: KEY.chart, chartVersion: KEY.chartVersion },
    },
    session: { kubeconfig: KUBECONFIG, scan: { key: KEY, id: 'scan-1', status: ScanStatus.Done, progress: [], result: RESULT } },
  }
  const withChoices = (infrastructure: Record<string, InfraChoice>): AppState => ({ ...SCANNED, answers: { ...SCANNED.answers, infrastructure } })
  const detect = (state: AppState, suggestions: Record<string, Suggestion>, hidden: string[] = []) =>
    reducer(state, { type: 'applyDetection', suggestions, hidden }).answers.infrastructure
  // Profile validation refuses a source without a mode (Step 4).
  const noSourceWithoutMode = (infrastructure: Record<string, InfraChoice>) =>
    expect(Object.values(infrastructure).filter((c) => c.source !== undefined && c.mode === '')).toEqual([])

  it.each<[string, Record<string, InfraChoice>, Record<string, Suggestion>, string[], Record<string, InfraChoice>]>([
    ['an undeclared dependency', {}, { vault: SET_CLUSTER }, [], {}],
    ['unset + set', {}, { certManager: SET_CLUSTER }, [], { certManager: DETECTED_A }],
    ['detected + set', { certManager: { ...DETECTED_A, answers: { issuer: 'old' } } }, { certManager: SET_CLUSTER }, [], { certManager: DETECTED_A }],
    ['detected + set with two issuers', { certManager: DETECTED_A }, { certManager: SET_TWO }, [], { certManager: { mode: 'cluster', source: DETECTED, answers: {} } }],
    ['detected + own-release set', { certManager: DETECTED_A }, { certManager: SET_OWN }, [], { certManager: { mode: 'bundled', source: DETECTED, answers: {} } }],
    ['detected + clear', { certManager: DETECTED_A }, { certManager: CLEAR }, [], {}],
    ['detected with a kept answer + clear', { certManager: { ...DETECTED_A, answers: { issuer: 'a', type: 'prod' } } }, { certManager: CLEAR }, [], { certManager: { mode: '', answers: { type: 'prod' } } }],
    ['detected + keep', { certManager: DETECTED_A }, { certManager: KEEP }, [], { certManager: DETECTED_A }],
    ['a user choice + set', { certManager: USER }, { certManager: SET_CLUSTER }, [], { certManager: USER }],
    ['a user choice + clear', { certManager: USER }, { certManager: CLEAR }, [], { certManager: USER }],
    ['hidden, unset + set', {}, { mongo: { ...SET_OWN, mode: 'cluster', probe: 'mongoOperator' } }, ['mongo'], {}],
    ['hidden, detected + set', { mongo: { mode: 'cluster', source: DETECTED, answers: {} } }, { mongo: { ...SET_OWN, probe: 'mongoOperator' } }, ['mongo'], {}],
    ['hidden, detected + keep', { mongo: { mode: 'cluster', source: DETECTED, answers: {} } }, { mongo: { ...KEEP, probe: 'mongoOperator' } }, ['mongo'], {}],
    ['hidden, a user choice', { mongo: { mode: 'bundled', answers: {} } }, { mongo: { ...CLEAR, probe: 'mongoOperator' } }, ['mongo'], { mongo: { mode: 'bundled', answers: {} } }],
  ])('merges detection: %s', (_name, before, suggestions, hidden, want) => {
    const got = detect(withChoices(before), suggestions, hidden)
    expect(got).toEqual(want)
    noSourceWithoutMode(got)
  })

  it.each(['denied', 'failed', 'controller not seen', 'unreachable'])('keeps a detected choice on a %s keep', (probe) => {
    const state = withChoices({ certManager: DETECTED_A })
    expect(reducer(state, { type: 'applyDetection', suggestions: { certManager: { ...KEEP, probe } }, hidden: [] })).toBe(state)
  })

  it('writes nothing before the dependencies are loaded', () => {
    expect(detect({ ...withChoices({}), dependencies: undefined }, { certManager: SET_CLUSTER })).toEqual({})
  })

  const MIXED = withChoices({ certManager: DETECTED_A, postgres: { mode: 'bundled', answers: {} } })
  it.each<[string, Action, boolean]>([
    ['another context', { type: 'setTarget', target: { context: 'kind-b' } }, true],
    ['a switch to file', { type: 'setTarget', target: { type: TargetType.File } }, true],
    ['another kubeconfig', { type: 'setSession', session: { kubeconfig: '/other/config' } }, true],
    ['another release name', { type: 'setTarget', target: { releaseName: 'other' } }, false],
    ['another namespace', { type: 'setTarget', target: { namespace: 'other' } }, false],
  ])('clears the scan on %s; reset detected choices: %s', (_name, action, reset) => {
    const next = reducer(MIXED, action)
    expect(next.session.scan).toBeUndefined()
    expect(next.answers.infrastructure).toEqual(reset ? { postgres: { mode: 'bundled', answers: {} } } : MIXED.answers.infrastructure)
    noSourceWithoutMode(next.answers.infrastructure)
  })

  it.each<[string, Action]>([
    ['the chart version', { type: 'setTarget', target: { chartVersion: '10.15.0' } }],
    ['the chart', { type: 'setTarget', target: { chart: 'trust-anchor' } }],
  ])('clears the scan on a change of %s', (_name, action) => {
    expect(reducer(MIXED, action).session.scan).toBeUndefined()
  })

  it('clears the scan and every choice on a preset that switches the chart', () => {
    const ta = 'trust-anchor'
    const profile: Profile = { ...SAVED_PROFILE, model: { chart: ta, version: '1.3.6', revision: 1 }, target: { ...MIXED.answers.target, chart: ta, chartVersion: '' }, role: 'operator' }
    const chartSwitch = { fromChart: KEY.chart, fromVersion: KEY.chartVersion, toChart: ta, droppedChoices: [], carriedAnswers: [], droppedAnswers: [] }
    const next = reducer(MIXED, { type: 'roleApplied', profile, chartSwitch, change: null })
    expect(next.session.scan).toBeUndefined()
    expect(next.answers.infrastructure).toEqual({})
  })

  it.each<[string, Action]>([
    ['the environment', { type: 'setTarget', target: { environment: Environment.Development } }],
    ['create namespace', { type: 'setTarget', target: { createNamespace: true } }],
    ['the same kubeconfig', { type: 'setSession', session: { kubeconfig: KUBECONFIG } }],
  ])('keeps the scan and the detected choices on a change of %s', (_name, action) => {
    const next = reducer(MIXED, action)
    expect(next.session.scan).toBe(MIXED.session.scan)
    expect(next.answers.infrastructure).toBe(MIXED.answers.infrastructure)
  })

  it('resets a detected mongo choice when a feature change hides it, and keeps a user one', () => {
    const shown = { 'market.local': { enabled: true, source: 'user' } } as const
    const base = withChoices({ mongo: { mode: 'cluster', source: DETECTED, answers: {} } })
    const detected = { ...base, answers: { ...base.answers, features: shown } }
    const hidden = { 'market.local': { enabled: false, source: 'user' } } as const
    expect(reducer(detected, { type: 'featuresChanged', features: hidden }).answers.infrastructure).toEqual({})
    const user = { ...detected, answers: { ...detected.answers, infrastructure: { mongo: { mode: 'cluster', answers: {} } } } }
    expect(reducer(user, { type: 'featuresChanged', features: hidden }).answers.infrastructure).toEqual({ mongo: { mode: 'cluster', answers: {} } })
  })

  it.each<[string, Action]>([
    ['a mode', { type: 'setInfraMode', dependency: 'certManager', mode: 'bundled' }],
    ['an answer', { type: 'setInfraAnswer', dependency: 'certManager', question: 'issuer', value: 'mine' }],
  ])('drops the source on a user edit of %s', (_name, action) => {
    expect(reducer(withChoices({ certManager: DETECTED_A }), action).answers.infrastructure.certManager?.source).toBeUndefined()
  })

  it('keeps the source when loading prunes an answer, and drops it with a pruned mode', () => {
    const stale = withChoices({ certManager: { ...DETECTED_A, answers: { issuer: 'a', gone: 'x' } }, postgres: { mode: 'gone', source: DETECTED, answers: {} } })
    const next = reducer(stale, { type: 'infrastructureLoaded', dependencies: [CERT_MANAGER, POSTGRES, MONGO] })
    expect(next.answers.infrastructure).toEqual({ certManager: DETECTED_A, postgres: { mode: '', answers: {} } })
  })

  it('ignores progress and results of another scan', () => {
    const scanning = reducer(SCANNED, { type: 'scanStarted', key: KEY, id: 'scan-2' })
    expect(reducer(scanning, { type: 'scanProbe', id: 'scan-1', probe: 'otel', status: 'found' })).toBe(scanning)
    expect(reducer(scanning, { type: 'scanFinished', id: 'scan-1', result: RESULT })).toBe(scanning)
    const probed = reducer(scanning, { type: 'scanProbe', id: 'scan-2', probe: 'otel', status: 'found' })
    expect(probed.session.scan?.progress).toEqual([{ probe: 'otel', status: 'found' }])
    const unreachable = reducer(probed, { type: 'scanFinished', id: 'scan-2', result: { ...RESULT, reachable: false, reason: 'timeout' } })
    expect(unreachable.session.scan?.status).toBe(ScanStatus.Unreachable)
  })
})

describe('reducer: participants lookup and reconfigure', () => {
  const KEY: ScanKey = { kubeconfig: KUBECONFIG, context: 'kind-a', release: 'provider', namespace: 'provider', chart: 'data-space-connector', chartVersion: '10.16.0' }
  const LOOKUP_KEY: ScanKey = { ...KEY, release: '', namespace: '' }
  const RESULT: ScanResult = { reachable: true, context: 'kind-a', probes: [], suggestions: {} }
  const BOTH: AppState = {
    ...BUSY,
    answers: {
      ...BUSY.answers,
      target: { ...BUSY.answers.target, type: TargetType.Cluster, context: 'kind-a', namespace: 'provider', releaseName: 'provider' },
    },
    session: {
      kubeconfig: KUBECONFIG,
      scan: { key: KEY, id: 'scan-1', status: ScanStatus.Done, progress: [], result: RESULT },
      lookup: { key: LOOKUP_KEY, id: 'lookup-1', status: ScanStatus.Done, progress: [], result: RESULT },
    },
    reconfigure: { namespace: 'provider', releaseName: 'provider' },
  }

  it('fills the lookup slot and leaves the scan alone', () => {
    const started = reducer({ ...BOTH, session: { kubeconfig: KUBECONFIG } }, { type: 'scanStarted', key: LOOKUP_KEY, id: 'lookup-2', slot: ScanSlot.Lookup })
    expect(started.session.scan).toBeUndefined()
    expect(reducer(started, { type: 'scanFinished', id: 'lookup-2', result: RESULT }).session.lookup?.status).toBe(ScanStatus.Scanning)
    const done = reducer(started, { type: 'scanFinished', id: 'lookup-2', result: RESULT, slot: ScanSlot.Lookup })
    expect(done.session.lookup).toMatchObject({ status: ScanStatus.Done, result: RESULT })
    expect(reducer(started, { type: 'scanAborted', id: 'lookup-2', slot: ScanSlot.Lookup }).session.lookup).toBeUndefined()
  })

  it.each<[string, Action, boolean, boolean]>([
    ['a typed namespace', { type: 'setTarget', target: { namespace: 'provider-2' } }, false, true],
    ['a typed release name', { type: 'setTarget', target: { releaseName: 'provider-2' } }, false, true],
    ['the shared-cluster answer', { type: 'setTarget', target: { sharedCluster: true } }, true, true],
    ['another context', { type: 'setTarget', target: { context: 'kind-b' } }, false, false],
    ['another kubeconfig', { type: 'setSession', session: { kubeconfig: '/other/config' } }, false, false],
  ])('on %s keeps scan and confirmation %s, the lookup %s', (_name, action, keepsScan, keepsLookup) => {
    const next = reducer(BOTH, action)
    expect(next.session.scan !== undefined).toBe(keepsScan)
    expect(next.reconfigure !== undefined).toBe(keepsScan)
    expect(next.session.lookup !== undefined).toBe(keepsLookup)
  })

  it('confirms only a named target and withdraws the confirmation', () => {
    const unconfirmed = { ...BOTH, reconfigure: undefined }
    expect(reducer(unconfirmed, { type: 'setReconfigure', confirmed: true }).reconfigure).toEqual({ namespace: 'provider', releaseName: 'provider' })
    const unnamed = { ...unconfirmed, answers: { ...unconfirmed.answers, target: { ...unconfirmed.answers.target, releaseName: '' } } }
    expect(reducer(unnamed, { type: 'setReconfigure', confirmed: true }).reconfigure).toBeUndefined()
    expect(reducer(BOTH, { type: 'setReconfigure', confirmed: false }).reconfigure).toBeUndefined()
  })

  it('round-trips the shared-cluster answer through the profile', () => {
    const shared = reducer(BOTH, { type: 'setTarget', target: { sharedCluster: true } })
    expect(toProfile(shared).target.sharedCluster).toBe(true)
    expect(reducer(shared, { type: 'setTarget', target: { sharedCluster: false } }).answers.target.sharedCluster).toBe(false)
  })
})

describe('reducer: configuration pages', () => {
  it.each<[string, Action]>([
    ['a new configuration', { type: 'newConfiguration' }],
    ['a loaded file', { type: 'fileLoaded', report: REPORT, file: FILE }],
    ['an opened profile', { type: 'profileOpened', path: PROFILE_PATH, profile: SAVED_PROFILE, notes: [] }],
  ])('drops a failed pages request on %s', (_name, action) => {
    const failed = reducer(BUSY, { type: 'pagesFailed', message: 'unknown chart version' })
    expect(failed.pagesError).toBe('unknown chart version')
    expect(reducer(failed, action)).toMatchObject({ pages: undefined, pagesError: undefined })
  })
})
