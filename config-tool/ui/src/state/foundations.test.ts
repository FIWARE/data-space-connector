import { describe, expect, it } from 'vitest'
import type { CredentialType, Foundation, FoundationOption, FoundationType } from '../api/foundations'
import { emptyAnswers, UNANSWERED, type AnswerValue, type Environment } from './answers'
import { DID_FOUNDATIONS, DID_METHOD, FOUNDATIONS, RESOURCE_PROFILE } from '../test/api'
import {
  answerErrors,
  checkAnswer,
  derivedDefault,
  dropMismatched,
  featureAnswers,
  featureOff,
  type FeatureAnswers,
  fullname,
  MAX_CREDENTIAL_TYPES,
  MAX_HOSTNAME_LENGTH,
  MAX_RESOURCE_NAME,
  MAX_URL_LENGTH,
  MSG_BOOL,
  MSG_CREDENTIAL_TYPES,
  MSG_CREDENTIAL_TYPES_LENGTH,
  MSG_DID,
  MSG_DOMAIN,
  MSG_HOSTNAME,
  MSG_SECRET_NAME,
  MSG_PLAIN_LINE,
  MSG_QUANTITY,
  MSG_STRING,
  MSG_URL,
  MSG_URL_LENGTH,
  msgChoice,
  msgPrefix,
  reservedRefs,
  resolvedAnswer,
  TARGET_ENVIRONMENT_REF,
  TARGET_NAMESPACE_REF,
  TARGET_RELEASE_REF,
  textAnswer,
  validAnswers,
} from './foundations'

/** No reserved ref resolves, as before Stage 1's environment is answered. */
const NONE = {}

/** `n` distinct credential types. */
function manyTypes(n: number): CredentialType[] {
  return Array.from({ length: n }, (_, i) => ({ type: `Credential${i}` }))
}

const METHODS: FoundationOption[] = [
  { value: 'did:web', label: 'Web', note: '' },
  { value: 'did:key', label: 'Key', note: 'Meant for local development.' },
]

describe('checkAnswer', () => {
  // Mirrors TestFoundationTypeCheck in Go, so both sides refuse the same answers.
  it.each<[FoundationType, string, string | undefined]>([
    ['string', 'Acme Corp', undefined],
    ['string', 'Müller & Söhne', undefined],
    ['string', '', MSG_PLAIN_LINE],
    ['string', 'Acme ', MSG_PLAIN_LINE],
    ['string', ' Acme', MSG_PLAIN_LINE],
    ['string', 'Müller "Sons"', MSG_PLAIN_LINE],
    ['string', '<b>', MSG_PLAIN_LINE],
    ['string', 'a\\b', MSG_PLAIN_LINE],
    ['string', 'two\nlines', MSG_PLAIN_LINE],
    ['string', 'tab\there', MSG_PLAIN_LINE],
    ['hostname', 'localhost', undefined],
    ['hostname', 'keycloak.example.org', undefined],
    ['secretName', 'private-ca', undefined],
    ['secretName', 'Private-CA', MSG_SECRET_NAME],
    ['secretName', 'private_ca', MSG_SECRET_NAME],
    ['hostname', 'Example.org', MSG_HOSTNAME],
    ['hostname', '-a.org', MSG_HOSTNAME],
    ['hostname', 'a..org', MSG_HOSTNAME],
    ['hostname', `${'a'.repeat(MAX_HOSTNAME_LENGTH - 4)}.org`, undefined],
    ['hostname', `${'a'.repeat(MAX_HOSTNAME_LENGTH)}.org`, MSG_HOSTNAME],
    ['domain', 'example.org', undefined],
    ['domain', '127.0.0.1.nip.io', undefined],
    ['domain', 'localhost', MSG_DOMAIN],
    ['domain', 'Example.org', MSG_HOSTNAME],
    ['domain', 'https://example.org', MSG_HOSTNAME],
    ['did', 'did:web:example.org', undefined],
    ['did', 'did:web:example.org%3A8443:user:alice', undefined],
    ['did', 'did:key:z6MkhaXgBZDvotDkL5257faiztiGiC2QtKLGpbnnEGta2doK', undefined],
    ['did', 'did:web:', MSG_DID],
    ['did', 'did:web', MSG_DID],
    ['did', 'DID:web:example.org', MSG_DID],
    ['did', 'did:Web:example.org', MSG_DID],
    ['did', 'did:web:example.org/path', MSG_DID],
    ['did', 'did:web:a"b', MSG_DID],
    ['did', 'did:web:a b', MSG_DID],
    ['did', 'did:web:example.org:', MSG_DID],
    ['did', 'did:web::', MSG_DID],
    ['did', 'did:web:a%', MSG_DID],
    ['did', 'did:web:a%zz', MSG_DID],
    // Mirrors the quantity rows of TestFoundationTypeCheck in Go.
    ['quantity', '1Gi', undefined],
    ['quantity', '500Mi', undefined],
    ['quantity', '10G', undefined],
    ['quantity', '2048', undefined],
    ['quantity', '0', MSG_QUANTITY],
    ['quantity', '01Gi', MSG_QUANTITY],
    ['quantity', '1.5Gi', MSG_QUANTITY],
    ['quantity', '1gi', MSG_QUANTITY],
    ['quantity', '1 Gi', MSG_QUANTITY],
    ['quantity', '', MSG_QUANTITY],
  ])('%s %j → %s', (type, value, message) => {
    expect(checkAnswer(type, value)).toBe(message)
  })

  // Mirrors the url, bool and credentialTypes rows of TestFoundationTypeCheck in Go.
  it.each<[FoundationType, AnswerValue, string | undefined]>([
    ['url', 'https://tir.127.0.0.1.nip.io/', undefined],
    ['url', 'http://tir.example.org:8080/v4/issuers?page=1', undefined],
    ['url', 'https://[::1]:8443', undefined],
    ['url', `https://tir.example.org/${'a'.repeat(MAX_URL_LENGTH)}`, MSG_URL_LENGTH],
    ['url', `https://tir.example.org/${'ü'.repeat(1100)}`, MSG_URL_LENGTH],
    ['url', 'https://tür.example.org/', undefined],
    ['url', "https://a!$&'()*+,;=b.example.org/", undefined],
    ['url', 'https://a%C3%BCb.example.org/', undefined],
    ['url', 'https://a{b}.example.org/', MSG_URL],
    ['url', 'https://a|b.example.org/', MSG_URL],
    ['url', 'https://a^b.example.org/', MSG_URL],
    ['url', 'https://a`b.example.org/', MSG_URL],
    ['url', 'https://a%41b.example.org/', MSG_URL],
    ['url', 'https://tir.example.org:x/', MSG_URL],
    ['url', 'https://x.org/%zz', MSG_URL],
    ['url', 'https://x.org/a%', MSG_URL],
    ['url', 'https://x.org/?a=%zz', undefined],
    ['url', 'tir.example.org', MSG_URL],
    ['url', '/v4/issuers', MSG_URL],
    ['url', 'ftp://tir.example.org/', MSG_URL],
    ['url', 'https://', MSG_URL],
    ['url', 'https:tir.example.org', MSG_URL],
    ['url', 'https://user:pass@tir.example.org/', MSG_URL],
    ['url', 'https://@tir.example.org/', MSG_URL],
    ['url', 'https://tir.example.org/#issuers', MSG_URL],
    ['url', 'https://tir.example.org/a b', MSG_URL],
    ['url', 'https://tir.example.org/<x>', MSG_URL],
    ['url', ' https://tir.example.org/', MSG_URL],
    ['url', true, MSG_STRING],
    ['string', ['Acme'] as unknown as AnswerValue, MSG_STRING],
    ['bool', true, undefined],
    ['bool', false, undefined],
    ['bool', 'true', MSG_BOOL],
    ['credentialTypes', [{ type: 'UserCredential' }], undefined],
    [
      'credentialTypes',
      [{ type: 'UserCredential', description: 'Employees of a participant' }, { type: 'LegalParticipant' }, { type: 'eu.europa.ec.eudi.pid_1' }],
      undefined,
    ],
    ['credentialTypes', [], MSG_CREDENTIAL_TYPES],
    ['credentialTypes', 'UserCredential', MSG_CREDENTIAL_TYPES],
    ['credentialTypes', ['UserCredential'] as unknown as AnswerValue, '[0] must be a mapping with type and an optional description'],
    ['credentialTypes', [{ description: 'no type' }] as unknown as AnswerValue, "[0].type must start with a letter, followed by letters, digits, '.', '_' and '-'"],
    ['credentialTypes', [{ type: '1Credential' }], "[0].type must start with a letter, followed by letters, digits, '.', '_' and '-'"],
    ['credentialTypes', [{ type: 'User Credential' }], "[0].type must start with a letter, followed by letters, digits, '.', '_' and '-'"],
    ['credentialTypes', [{ type: 'A', format: 'jwt_vc' }] as unknown as AnswerValue, '[0] has a key other than type and description'],
    ['credentialTypes', [{ type: 'A', description: ' padded' }], `[0].description ${MSG_PLAIN_LINE}`],
    ['credentialTypes', [{ type: 'A', description: 1 }] as unknown as AnswerValue, `[0].description ${MSG_STRING}`],
    ['credentialTypes', [{ type: 'A' }, { type: 'A' }], '[1].type repeats an earlier type'],
    ['credentialTypes', manyTypes(MAX_CREDENTIAL_TYPES), undefined],
    ['credentialTypes', manyTypes(MAX_CREDENTIAL_TYPES + 1), MSG_CREDENTIAL_TYPES_LENGTH],
  ])('%s %j → %s', (type, value, message) => {
    expect(checkAnswer(type, value)).toBe(message)
  })

  it.each<[AnswerValue | undefined, string | undefined]>([
    ['Acme', 'Acme'],
    [true, undefined],
    [[{ type: 'A' }], undefined],
    [undefined, undefined],
  ])('textAnswer(%j) → %j', (value, text) => {
    expect(textAnswer(value)).toBe(text)
  })

  // Mirrors TestCompiledFoundationCheck in Go.
  it.each<[string, string | undefined]>([
    ['did:web', undefined],
    ['did:key', undefined],
    ['did:ebsi', 'must be one of did:web, did:key'],
  ])('choice %j → %s', (value, message) => {
    expect(checkAnswer('choice', value, METHODS)).toBe(message)
  })

  it('refuses every choice when no options are known', () => {
    expect(checkAnswer('choice', 'did:web')).toBe(msgChoice([]))
  })
})

describe('answer validity', () => {
  const values = { 'org.displayName': 'Acme ', 'domain.base': 'example.org', 'host.other': 'Not Checked' }

  it('reports the format errors of declared answers only', () => {
    expect(answerErrors(values, FOUNDATIONS.foundations, NONE)).toEqual({ 'org.displayName': MSG_PLAIN_LINE })
  })

  it('checks a choice against its options', () => {
    const method: Foundation = { ...DID_METHOD, options: METHODS }
    expect(answerErrors({ 'did.method': 'did:ebsi' }, [method], NONE)).toEqual({ 'did.method': msgChoice(METHODS) })
    expect(answerErrors({ 'did.method': 'did:key' }, [method], NONE)).toEqual({})
  })

  it.each([
    ['without the foundations', undefined, values],
    ['with the foundations', FOUNDATIONS.foundations, { 'domain.base': 'example.org', 'host.other': 'Not Checked' }],
  ])('keeps an invalid answer out of what is sent %s', (_, foundations, sent) => {
    expect(validAnswers(values, foundations, NONE)).toEqual(sent)
  })
})

describe('resolution', () => {
  const all = DID_FOUNDATIONS.foundations

  it.each([
    ['a choice falls back to its constant default', 'did.method', {}, 'did:web'],
    ['a did:web DID derives from the domain', 'did.value', { 'domain.base': 'example.org' }, 'did:web:example.org'],
    ['a derived DID waits for the domain', 'did.value', {}, undefined],
    ['a did:key DID has no default', 'did.value', { 'domain.base': 'example.org', 'did.method': 'did:key' }, undefined],
    ['a given answer wins over the default', 'did.value', { 'domain.base': 'example.org', 'did.value': 'did:web:other.org' }, 'did:web:other.org'],
  ])('%s', (_, id, values, want) => {
    expect(resolvedAnswer(id, values, all, NONE)).toEqual(want)
  })

  it.each([
    ['refuses a DID of another method', { 'did.method': 'did:key', 'did.value': 'did:web:example.org' }, { 'did.value': msgPrefix('did:key:') }],
    ['accepts a DID of the chosen method', { 'did.method': 'did:key', 'did.value': 'did:key:z6Mk' }, {}],
    ['checks the prefix against the default method', { 'did.value': 'did:key:z6Mk' }, { 'did.value': msgPrefix('did:web:') }],
  ])('%s', (_, values, want) => {
    expect(answerErrors(values, all, NONE)).toEqual(want)
  })

  it.each([
    ['drops a DID the new method no longer matches', { 'did.method': 'did:key', 'did.value': 'did:web:example.org' }, { 'did.method': 'did:key' }],
    ['keeps a DID that still matches', { 'did.method': 'did:key', 'did.value': 'did:key:z6Mk' }, { 'did.method': 'did:key', 'did.value': 'did:key:z6Mk' }],
  ])('%s', (_, values, want) => {
    expect(dropMismatched(values, 'did.method', all, NONE)).toEqual(want)
  })

  it('keeps a mismatched DID when the change is the DID itself', () => {
    const values = { 'did.value': 'did:key:z6Mk' }
    expect(dropMismatched(values, 'did.value', all, NONE)).toBe(values)
  })
})

describe('reserved refs', () => {
  const all = [RESOURCE_PROFILE]
  const target = (environment: Environment | typeof UNANSWERED) => ({ ...emptyAnswers().target, environment })

  it.each([
    ['the environment derives the profile', 'production', {}, 'production'],
    ['an unanswered environment leaves it unresolved', UNANSWERED, {}, undefined],
    ['a given profile beats the environment', 'production', { 'resources.profile': 'custom' }, 'custom'],
  ] as const)('%s', (_, environment, values, want) => {
    expect(resolvedAnswer(RESOURCE_PROFILE.id, values, all, reservedRefs(target(environment)))).toEqual(want)
  })

  it('resolves only the answered environment', () => {
    expect(reservedRefs(target(UNANSWERED))).toEqual({})
    expect(reservedRefs(target('development'))).toEqual({ [TARGET_ENVIRONMENT_REF]: 'development' })
  })

  it('never turns the environment into an answer', () => {
    const values = { 'resources.profile': 'custom' }
    const reserved = reservedRefs(target('production'))
    expect(validAnswers(values, all, reserved)).toEqual(values)
    expect(dropMismatched(values, 'resources.profile', all, reserved)).toBe(values)
    expect(answerErrors({}, all, reserved)).toEqual({})
  })
})

describe('release and namespace refs, fullname and defaultWhen set', () => {
  const HTTPS: Foundation = { ...RESOURCE_PROFILE, id: 'proxy.https', type: 'url', group: 'network', default: '', options: [], targets: [] }
  const NO: Foundation = {
    ...HTTPS,
    id: 'proxy.no',
    type: 'string',
    default: 'localhost,{{ .target.namespace }}.svc,{{ fullname .target.release "keycloak" }}',
    defaultWhen: { id: HTTPS.id, equals: '', set: true },
  }
  const all = [HTTPS, NO]
  const proxy = 'http://proxy:3128'
  const target = (releaseName: string, namespace: string) => ({ ...emptyAnswers().target, releaseName, namespace })

  it('seeds release and namespace once Stage 1 has them', () => {
    expect(reservedRefs(target('', ''))).toEqual({})
    expect(reservedRefs(target('provider', 'dsc'))).toEqual({ [TARGET_RELEASE_REF]: 'provider', [TARGET_NAMESPACE_REF]: 'dsc' })
  })

  it.each([
    ['not derived while the gating answer is unset, though its refs resolve', {}, target('provider', 'dsc'), undefined],
    ['derived once the gating answer is given', { 'proxy.https': proxy }, target('provider', 'dsc'), 'localhost,dsc.svc,provider-keycloak'],
    ['fullname keeps a release that contains the chart', { 'proxy.https': proxy }, target('my-keycloak', 'dsc'), 'localhost,dsc.svc,my-keycloak'],
    ['waits for the release', { 'proxy.https': proxy }, target('', 'dsc'), undefined],
    ['a given answer wins', { 'proxy.https': proxy, 'proxy.no': 'x' }, target('provider', 'dsc'), 'x'],
  ])('%s', (_, values, t, want) => {
    expect(resolvedAnswer(NO.id, values, all, reservedRefs(t))).toEqual(want)
  })

  it('counts a given bool as set', () => {
    const flag: Foundation = { ...HTTPS, id: 'flag', type: 'bool' }
    const gated: Foundation = { ...NO, default: 'on', defaultWhen: { id: flag.id, equals: '', set: true } }
    expect(resolvedAnswer(gated.id, { flag: false }, [flag, gated], NONE)).toBe('on')
  })

  const long = 'r'.repeat(54)
  it.each([
    ['release contains chart', 'provider-keycloak', 'keycloak', 'provider-keycloak'],
    ['release equals chart', 'keycloak', 'keycloak', 'keycloak'],
    ['prefixed', 'provider', 'keycloak', 'provider-keycloak'],
    [`truncated to ${MAX_RESOURCE_NAME}`, long, 'keycloak-x', `${long}-keycloak-x`.slice(0, MAX_RESOURCE_NAME)],
    ['trailing dash trimmed', 'r'.repeat(62), 'keycloak', 'r'.repeat(62)],
  ])('fullname: %s', (_, release, chart, want) => {
    expect(fullname(release, chart)).toBe(want)
  })
})

describe('derivedDefault', () => {
  it.each([
    ['a fullname of a reserved ref', '{{ fullname .target.release "keycloak" }}', true],
    ['a reserved ref', RESOURCE_PROFILE.default, true],
    ['an answer ref', 'did:web:{{ .domain.base }}', true],
    ['a constant', DID_METHOD.default, false],
    ['no default', '', false],
  ])('%s', (_, template, want) => {
    expect(derivedDefault({ default: template })).toBe(want)
  })
})

describe('featureOff', () => {
  const GATED = { features: ['identity.issuer'] }
  const ON = { 'identity.issuer': { enabled: true, source: 'preset' as const } }
  const OFF = { 'identity.issuer': { enabled: false, source: 'user' as const } }
  it.each<[string, Pick<Foundation, 'features'>, FeatureAnswers, boolean]>([
    ['nothing is off before a role is picked', GATED, { role: undefined, features: {} }, false],
    ['an ungated foundation is never off', { features: [] }, { role: 'provider', features: {} }, false],
    ['an enabled feature is on', GATED, { role: 'provider', features: ON }, false],
    ['a disabled feature is off', GATED, { role: 'provider', features: OFF }, true],
    ['a feature the role does not offer is off', GATED, { role: 'provider', features: {} }, true],
    ['an unrecorded recommended feature is on', GATED, { role: 'provider', features: {}, preset: { 'identity.issuer': 'recommended' } }, false],
    ['an unrecorded required feature is on', GATED, { role: 'provider', features: {}, preset: { 'identity.issuer': 'required' } }, false],
    ['an unrecorded available feature is off', GATED, { role: 'provider', features: {}, preset: { 'identity.issuer': 'available' } }, true],
    ['a recorded toggle outweighs the preset', GATED, { role: 'provider', features: OFF, preset: { 'identity.issuer': 'required' } }, true],
  ])('%s', (_name, f, answers, off) => {
    expect(featureOff(f, answers)).toBe(off)
  })

  it.each<[string, string | undefined, FeatureAnswers['preset']]>([
    ['the chosen role', 'provider', { 'identity.issuer': 'recommended' }],
    ['no role', undefined, undefined],
  ])('featureAnswers takes the preset of %s', (_name, role, preset) => {
    const rolePresets = { provider: { 'identity.issuer': 'recommended' as const }, consumer: { 'identity.issuer': 'available' as const } }
    expect(featureAnswers({ answers: { ...emptyAnswers(), role }, rolePresets }).preset).toEqual(preset)
  })
})
