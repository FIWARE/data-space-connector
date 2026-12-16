// The services table's client checks (ADR 0046): what Go's CheckTable refuses, and which rows still reach the server.
import { describe, expect, it } from 'vitest'
import type { FeatureQuestions, Question, ServiceRowAnswer, ServicesOffer } from '../api/configuration'
import { toProfile } from '../api/profile'
import { withoutInvalidQuestions } from './configuration'
import { initialState } from './reducer'
import { StageId } from './stageIds'
import {
  checkServiceTable,
  effectiveRows,
  MSG_DUPLICATE_ID,
  MSG_HOST_TAKEN,
  MSG_ID,
  MSG_OWN_FEATURE,
  MSG_PUBLIC_HOST,
  MSG_REMOVED_OWN,
  MSG_SEED_FEATURE,
  MSG_SEED_ID,
  validServiceRows,
} from './services'

const SCORPIO = 'data.scorpio'
const EXTERNAL = 'data.external'
const TABLE_ID = 'access.policies.services'
const FREE_HOST = 'host.contractManagement'

const row = (id: string, feature: string, publicHost: string): ServiceRowAnswer => ({
  id,
  feature,
  address: { host: `${id}-svc`, port: 8080 },
  publicHost,
  scopes: [{ name: 'default', credentials: [{ type: 'UserCredential' }] }],
})
const DATA_SERVICE = row('data-service', SCORPIO, 'host.dataService')
const OWN = row('own-service', EXTERNAL, FREE_HOST)
const REMOVED: ServiceRowAnswer = { id: DATA_SERVICE.id, removed: true }
const DRAFT: ServiceRowAnswer = { id: '', feature: EXTERNAL, address: { host: '' }, publicHost: FREE_HOST, scopes: [{ name: 'default', credentials: [] }] }

const OFFER: ServicesOffer = {
  ownFeature: EXTERNAL,
  credentialTypes: { id: 'dataspace.credentialTypes', label: 'Credential types', stage: StageId.Foundations },
  hosts: [
    { id: 'host.dataService', label: 'Data service', stage: StageId.Foundations, seed: DATA_SERVICE.id },
    { id: FREE_HOST, label: 'Contract management', stage: StageId.Foundations, seed: '' },
  ],
  seeds: [{ feature: SCORPIO, row: DATA_SERVICE }],
  formats: ['jwt_vc_json', 'dc+sd-jwt'],
  issuers: ['local', 'any'],
}

const TABLE: Question = {
  answerId: TABLE_ID,
  id: 'services',
  label: 'Protected services',
  help: '',
  type: 'serviceTable',
  options: [],
  default: null,
  minimum: null,
  required: false,
  docs: '',
  renders: [],
  inheritsFrom: null,
  services: OFFER,
}
const FEATURES: FeatureQuestions[] = [{ feature: 'access.policies', title: 'Policy enforcement', summary: '', docs: '', keys: [], questions: [TABLE] }]

describe('state/services', () => {
  it.each<[string, ServiceRowAnswer[], string | undefined, ServiceRowAnswer[]]>([
    ['a valid table', [REMOVED, OWN], undefined, [REMOVED, OWN]],
    ['an empty draft next to a removed seed', [REMOVED, DRAFT], `[2] ${MSG_ID}`, [REMOVED]],
    ['a repeated id', [OWN, OWN], `[2] ${MSG_DUPLICATE_ID}`, [OWN]],
    ['an own row with a seed id', [OWN, { ...OWN, id: DATA_SERVICE.id }], `[2] ${MSG_SEED_ID}`, [OWN]],
    ['an edited seed with another feature', [{ ...DATA_SERVICE, feature: 'contract.tmforum' }], `[1] ${MSG_SEED_FEATURE}`, []],
    ['an own row with another feature', [{ ...OWN, feature: SCORPIO }], `[1] ${MSG_OWN_FEATURE}`, []],
    ['a removed own row', [{ id: OWN.id, removed: true }], `[1] ${MSG_REMOVED_OWN}`, []],
    ['an own row on a seed host', [OWN, { ...OWN, id: 'other', publicHost: 'host.dataService' }], `[2] ${MSG_HOST_TAKEN}`, [OWN]],
    ['an own row on a host off the list', [REMOVED, { ...OWN, publicHost: 'host.dsp' }], `[2] ${MSG_PUBLIC_HOST}`, [REMOVED]],
    ['an edit taking the host of an own row', [OWN, { ...DATA_SERVICE, publicHost: FREE_HOST }], `[1] ${MSG_HOST_TAKEN}`, [{ ...DATA_SERVICE, publicHost: FREE_HOST }]],
  ])('judges %s and keeps the rows the server accepts', (_, stored, error, valid) => {
    expect(checkServiceTable(OFFER, stored)).toBe(error)
    expect(validServiceRows(OFFER, stored)).toEqual(valid)
  })

  it('keeps an own row that reuses a seed id in place instead of overlaying the seed', () => {
    const stored = [OWN, { ...OWN, id: DATA_SERVICE.id }]
    expect(effectiveRows(OFFER, stored).map((r) => [r.row.id, r.kind, r.index])).toEqual([
      [DATA_SERVICE.id, 'seeded', -1],
      [OWN.id, 'own', 0],
      [DATA_SERVICE.id, 'own', 1],
    ])
  })

  it('sends a removed seed although a draft own row is invalid', () => {
    const values = { [TABLE_ID]: [REMOVED, DRAFT] }
    expect(withoutInvalidQuestions(values, FEATURES)).toEqual({ [TABLE_ID]: [REMOVED] })
    const state = { ...initialState, questions: FEATURES, answers: { ...initialState.answers, values } }
    expect(toProfile(state).answers?.[TABLE_ID]).toEqual([REMOVED])
  })

  it('drops a table that keeps no valid row', () => {
    expect(withoutInvalidQuestions({ [TABLE_ID]: [DRAFT] }, FEATURES)).toEqual({})
  })
})
