import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import type { Foundation } from '../api/foundations'
import type { Dependency } from '../api/infrastructure'
import type { Finding, RenderResult } from '../api/render'
import { Chrome } from '../chrome/Chrome'
import { PUBLIC_NAMES_URL, repositoryDocUrl } from '../links'
import { STAGES } from '../stages'
import { initialState, type AppState } from '../state/reducer'
import { answerFieldId, fieldElementId, type FieldId } from '../state/openQuestions'
import { StageId, stageNumber } from '../state/stageIds'
import { MSG_DOMAIN, MSG_HOSTNAME, MSG_PLAIN_LINE } from '../state/foundations'
import { StoreProvider } from '../state/store'
import { DID_FOUNDATIONS, DID_METHOD, DID_VALUE, DOMAIN_WARNING, FOUNDATIONS, INFRASTRUCTURE, KEYCLOAK, mockApi, NO_VALUES, VAULT, renderWithFindings, type FoundationFakes, type RenderBody } from '../test/api'
import { READ_MORE } from './findingsText'
import { usedByText } from './foundationText'
import { RESET_LABEL } from './AnswerField'
import {
  DERIVED_PENDING,
  DIFF_HEADING,
  EDIT_LABEL,
  FOUNDATIONS_HEADING,
  HOSTS_HEADING,
  HOSTS_PENDING,
  PINNED_BADGE,
  PINNED_HEADING,
  REDERIVED_HEADING,
  RESOLVE_LINK,
} from './Foundations'
import { RENDER_DEBOUNCE_MS } from './debounce'
import { PINNED_LABEL, stageLabelText, wouldDerive } from './pinsText'

function foundation(id: string): Foundation {
  const found = FOUNDATIONS.foundations.find((f) => f.id === id)
  if (!found) throw new Error(`no foundation ${id}`)
  return found
}

const DISPLAY_NAME = foundation('org.displayName')
const BASE_DOMAIN = foundation('domain.base')
const KEYCLOAK_HOST = foundation('host.keycloak')
const BASE = 'example.org'
const OLD_BASE = 'old.org'
const FRONTEND_URL = 'keycloak.realm.frontendUrl'

const ON_FOUNDATIONS: AppState = {
  ...initialState,
  entered: true,
  stage: StageId.Foundations,
  visited: [StageId.Target, StageId.Role, StageId.Foundations],
  answers: { ...initialState.answers, role: 'provider', features: { 'identity.issuer': { enabled: true, source: 'preset' } } },
}

function renderFoundations(state: AppState = ON_FOUNDATIONS, foundations: FoundationFakes = {}, dependencies?: readonly Dependency[]) {
  const infrastructure = dependencies ? () => ({ ...INFRASTRUCTURE, dependencies: [...dependencies] }) : undefined
  const fetchMock = mockApi(undefined, undefined, undefined, {}, {}, {}, foundations, {}, infrastructure)
  render(
    <StoreProvider initial={state}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
  return fetchMock
}

const pastDebounce = () => new Promise((resolve) => setTimeout(resolve, RENDER_DEBOUNCE_MS * 2))
const panel = (name: string) => screen.getByRole('group', { name })
const domainInput = () => screen.findByLabelText(BASE_DOMAIN.label)

describe('Foundations', () => {
  it('shows each answer with the count of values and components it reaches', async () => {
    renderFoundations()
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
    await screen.findByLabelText(DISPLAY_NAME.label)
    expect(within(panel('Organization')).getByRole('button', { name: 'used by 1 value in 1 component' })).toBeInTheDocument()
    expect(within(panel('Network')).getByRole('button', { name: 'used by 3 values in 2 components' })).toBeInTheDocument()
  })

  it('lists the target paths only on demand', async () => {
    renderFoundations()
    await domainInput()
    const used = within(panel('Network')).getByRole('button', { name: usedByText(BASE_DOMAIN) })
    expect(used).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('list', { name: `Where ${BASE_DOMAIN.label} is used` })).not.toBeInTheDocument()
    await userEvent.click(used)
    const list = screen.getByRole('list', { name: `Where ${BASE_DOMAIN.label} is used` })
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual(BASE_DOMAIN.targets.map((t) => t.path))
  })

  it('derives the hosts from the base domain once it is answered', async () => {
    renderFoundations()
    const hosts = within(await screen.findByRole('group', { name: HOSTS_HEADING }))
    expect(hosts.getByLabelText(KEYCLOAK_HOST.label)).toHaveTextContent(HOSTS_PENDING)
    await userEvent.type(await domainInput(), BASE)
    expect(hosts.getByLabelText(KEYCLOAK_HOST.label)).toHaveTextContent(`keycloak.${BASE}`)
  })

  it('shows the hosts as pending while the base domain is invalid, as the render writes none', async () => {
    renderFoundations()
    const hosts = within(await screen.findByRole('group', { name: HOSTS_HEADING }))
    await userEvent.type(await domainInput(), 'Example.org')
    expect(hosts.getByLabelText(KEYCLOAK_HOST.label)).toHaveTextContent(HOSTS_PENDING)
  })

  it.each([
    [DISPLAY_NAME.label, repositoryDocUrl(DISPLAY_NAME.doc)],
    [BASE_DOMAIN.label, repositoryDocUrl(BASE_DOMAIN.doc)],
    [KEYCLOAK_HOST.label, repositoryDocUrl(KEYCLOAK_HOST.doc)],
  ])('links the documentation of %s', async (label, href) => {
    renderFoundations()
    expect(await screen.findByRole('link', { name: `About ${label} ↗` })).toHaveAttribute('href', href)
  })

  it('links why public names have to resolve inside the cluster', async () => {
    renderFoundations()
    expect(await screen.findByRole('link', { name: RESOLVE_LINK })).toHaveAttribute('href', PUBLIC_NAMES_URL)
  })

  it('carries a marked answer into Review and back to its field', async () => {
    renderFoundations()
    await domainInput()
    await userEvent.click(screen.getByRole('button', { name: `Ask ${BASE_DOMAIN.label} later` }))
    await userEvent.click(within(screen.getByRole('navigation', { name: 'Stages' })).getByRole('button', { name: /Review/ }))
    const open = screen.getByRole('heading', { name: /Open questions/ }).closest('div') as HTMLElement
    expect(within(open).getByText(BASE_DOMAIN.label)).toBeInTheDocument()
    await userEvent.click(within(open).getByRole('button', { name: `Go to ${BASE_DOMAIN.label}` }))
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(FOUNDATIONS_HEADING)
    await waitFor(() => expect(screen.getByLabelText(BASE_DOMAIN.label)).toHaveFocus())
  })

  it('renders on entry as the baseline without a diff and shows the grouped diff after a domain change', async () => {
    const answered = { ...ON_FOUNDATIONS, answers: { ...ON_FOUNDATIONS.answers, values: { 'domain.base': OLD_BASE } } }
    const fetchMock = renderFoundations(answered)
    const renders = () => fetchMock.mock.calls.filter(([url]) => url === '/api/render')
    await waitFor(() => expect(renders()).toHaveLength(1))
    // The entry render adds every leaf against the server's empty tree; that is not an edit, so it is not shown.
    await screen.findByLabelText(BASE_DOMAIN.label)
    expect(screen.queryByRole('group', { name: DIFF_HEADING })).not.toBeInTheDocument()
    await userEvent.clear(await domainInput())
    await userEvent.type(await domainInput(), BASE)
    const diff = within(await screen.findByRole('group', { name: DIFF_HEADING }))
    const keycloak = within(diff.getByRole('group', { name: KEYCLOAK_HOST.label }))
    expect(keycloak.getByText(FRONTEND_URL).closest('li')).toHaveTextContent(`https://keycloak.${OLD_BASE} → https://keycloak.${BASE}`)
    const last = JSON.parse(String((renders().at(-1)?.[1] as RequestInit).body)) as RenderBody
    expect(last.profile.answers).toEqual({ 'domain.base': BASE })
  })

  it.each([
    [BASE_DOMAIN.label, 'Example.org', MSG_HOSTNAME],
    [BASE_DOMAIN.label, 'localhost', MSG_DOMAIN],
    [DISPLAY_NAME.label, 'Acme ', MSG_PLAIN_LINE],
  ])('shows a format error on %s %j, counts it and does not render it', async (label, value, message) => {
    const fetchMock = renderFoundations()
    const renders = () => fetchMock.mock.calls.filter(([url]) => url === '/api/render')
    const input = await screen.findByLabelText(label)
    await waitFor(() => expect(renders()).toHaveLength(1))
    await userEvent.type(input, value)
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(input).toHaveAccessibleDescription(expect.stringContaining(message))
    expect(screen.getByText(/✖ \d+ errors/)).toHaveTextContent('✖ 1 errors')
    await pastDebounce()
    expect(renders()).toHaveLength(1)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('keeps the last valid render as the baseline while an intermediate value is invalid', async () => {
    const answered = { ...ON_FOUNDATIONS, answers: { ...ON_FOUNDATIONS.answers, values: { 'domain.base': OLD_BASE } } }
    const fetchMock = renderFoundations(answered)
    const renders = () => fetchMock.mock.calls.filter(([url]) => url === '/api/render')
    await waitFor(() => expect(renders()).toHaveLength(1))
    await userEvent.clear(await domainInput())
    await userEvent.type(await domainInput(), 'example')
    await pastDebounce()
    expect(renders()).toHaveLength(1)
    expect(screen.queryByRole('group', { name: DIFF_HEADING })).not.toBeInTheDocument()
    await userEvent.type(await domainInput(), '.org')
    const diff = within(await screen.findByRole('group', { name: DIFF_HEADING }))
    const keycloak = within(diff.getByRole('group', { name: KEYCLOAK_HOST.label }))
    expect(keycloak.getByText(FRONTEND_URL).closest('li')).toHaveTextContent(`https://keycloak.${OLD_BASE} → https://keycloak.${BASE}`)
  })

  it('flags a pinned leaf with the kept value and the value it would have become', async () => {
    const pinned: RenderResult = {
      tree: { leaves: [] },
      diff: {
        groups: [
          {
            foundation: 'host.keycloak',
            changes: [{ path: FRONTEND_URL, status: 'pinned', before: 'https://keycloak.old.org', after: `https://keycloak.${BASE}`, kept: 'https://idp.hand.org' }],
          },
        ],
      },
      derived: { rederived: [], pinned: [] },
      pins: [],
      findings: [],
      secrets: [],
      ...NO_VALUES,
    }
    renderFoundations(ON_FOUNDATIONS, { render: (body) => (body.profile.answers?.['domain.base'] ? pinned : { tree: { leaves: [] }, diff: { groups: [] }, derived: { rederived: [], pinned: [] }, pins: [], findings: [], secrets: [], ...NO_VALUES }) })
    await userEvent.type(await domainInput(), BASE)
    const item = (await screen.findByText(PINNED_LABEL)).closest('li')
    expect(item).toHaveTextContent(FRONTEND_URL)
    expect(item).toHaveTextContent(`keeps https://idp.hand.org, would have become https://keycloak.${BASE}`)
  })

  describe('hosts', () => {
    const HAND_HOST = 'idp.hand.org'
    const OTHER_HAND_HOST = 'login.hand.org'
    const withValues = (values: Record<string, string>, features = ON_FOUNDATIONS.answers.features): AppState => ({
      ...ON_FOUNDATIONS,
      answers: { ...ON_FOUNDATIONS.answers, values, features },
    })
    const hostsGroup = async () => within(await screen.findByRole('group', { name: HOSTS_HEADING }))
    const hostInput = () => screen.getByRole('textbox', { name: KEYCLOAK_HOST.label })
    const lastAnswers = (fetchMock: ReturnType<typeof renderFoundations>) => {
      const renders = fetchMock.mock.calls.filter(([url]) => url === '/api/render')
      return (JSON.parse(String((renders.at(-1)?.[1] as RequestInit).body)) as RenderBody).profile.answers
    }

    it('pins an edited host and sends it as an answer', async () => {
      const fetchMock = renderFoundations(withValues({ 'domain.base': BASE }))
      const hosts = await hostsGroup()
      await userEvent.click(hosts.getByRole('button', { name: `${EDIT_LABEL} ${KEYCLOAK_HOST.label}` }))
      await userEvent.clear(hostInput())
      await userEvent.type(hostInput(), HAND_HOST)
      expect(hosts.getByText(PINNED_BADGE)).toBeInTheDocument()
      expect(hosts.getByText(wouldDerive(`keycloak.${BASE}`))).toBeInTheDocument()
      await waitFor(() => expect(lastAnswers(fetchMock)).toEqual({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }))
    })

    it('resets a pinned host to the value it derives and drops the answer', async () => {
      const fetchMock = renderFoundations(withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }))
      const hosts = await hostsGroup()
      expect(hostInput()).toHaveValue(HAND_HOST)
      await userEvent.click(hosts.getByRole('button', { name: RESET_LABEL }))
      expect(hosts.getByLabelText(KEYCLOAK_HOST.label)).toHaveTextContent(`keycloak.${BASE}`)
      expect(hosts.queryByText(PINNED_BADGE)).not.toBeInTheDocument()
      await waitFor(() => expect(lastAnswers(fetchMock)).toEqual({ 'domain.base': BASE }))
    })

    it.each<[string, Record<string, string>, string, string]>([
      ['re-derives an unpinned host', {}, REDERIVED_HEADING, `${KEYCLOAK_HOST.label}: keycloak.${OLD_BASE} → keycloak.${BASE}`],
      [
        'keeps a pinned host and names what it would have become',
        { 'host.keycloak': HAND_HOST },
        PINNED_HEADING,
        `${KEYCLOAK_HOST.label}: keeps ${HAND_HOST}, would have become keycloak.${BASE}`,
      ],
    ])('on a domain change %s', async (_name, pinned, heading, line) => {
      const fetchMock = renderFoundations(withValues({ 'domain.base': OLD_BASE, ...pinned }))
      await waitFor(() => expect(fetchMock.mock.calls.filter(([url]) => url === '/api/render')).toHaveLength(1))
      await userEvent.clear(await domainInput())
      await userEvent.type(await domainInput(), BASE)
      const diff = within(await screen.findByRole('group', { name: DIFF_HEADING }))
      expect(diff.getByRole('group', { name: heading })).toHaveTextContent(line)
    })

    describe('an inherited Stage 6 question', () => {
      const INHERITED = { id: 'identity.statuslist.serverDomain', label: 'Status list server domain', stage: StageId.Configuration }
      const statusHost = (base: unknown) => `status.${String(base)}`
      // The server's DerivedDiff entry for the question, which follows the domain unless `kept` overrides it on Stage 6.
      const inheritingRender = (kept?: string) => {
        let prev: RenderBody['profile'] | undefined
        return (body: RenderBody): RenderResult => {
          const was = prev?.answers?.['domain.base']
          const now = body.profile.answers?.['domain.base']
          prev = body.profile
          const moved = was !== undefined && was !== now
          return {
            tree: { leaves: [] },
            diff: { groups: [] },
            derived: {
              rederived: moved && kept === undefined ? [{ ...INHERITED, before: statusHost(was), after: statusHost(now) }] : [],
              pinned: moved && kept !== undefined ? [{ ...INHERITED, kept, before: statusHost(was), after: statusHost(now) }] : [],
            },
            pins: [],
            findings: [],
            secrets: [],
            ...NO_VALUES,
          }
        }
      }
      const NAMED = stageLabelText(stageNumber(StageId.Configuration), INHERITED.label)

      it.each<[string, string | undefined, string, string]>([
        ['lists it by its label under re-derived while unanswered', undefined, REDERIVED_HEADING, `${NAMED}: ${statusHost(OLD_BASE)} → ${statusHost(BASE)}`],
        ['lists it under pinned once overridden', HAND_HOST, PINNED_HEADING, `${NAMED}: keeps ${HAND_HOST}, would have become ${statusHost(BASE)}`],
      ])('on a domain change %s', async (_name, kept, heading, line) => {
        const fetchMock = renderFoundations(withValues({ 'domain.base': OLD_BASE }), { render: inheritingRender(kept) })
        await waitFor(() => expect(fetchMock.mock.calls.filter(([url]) => url === '/api/render')).toHaveLength(1))
        await userEvent.clear(await domainInput())
        await userEvent.type(await domainInput(), BASE)
        const diff = within(await screen.findByRole('group', { name: DIFF_HEADING }))
        expect(await diff.findByRole('group', { name: heading })).toHaveTextContent(line)
      })
    })

    const OFF = { 'identity.issuer': { enabled: false, source: 'user' as const } }
    it('keeps a pinned host whose feature is off visible after Reset and shows the value it derives', async () => {
      const fetchMock = renderFoundations(withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }, OFF))
      const hosts = await hostsGroup()
      await userEvent.click(await hosts.findByRole('button', { name: RESET_LABEL }))
      expect(hosts.getByLabelText(KEYCLOAK_HOST.label)).toHaveTextContent(`keycloak.${BASE}`)
      await waitFor(() => expect(lastAnswers(fetchMock)).toEqual({ 'domain.base': BASE }))
    })

    it('keeps a pinned host whose feature is off mounted while its input is cleared and retyped', async () => {
      const fetchMock = renderFoundations(withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }, OFF))
      await hostsGroup()
      await userEvent.clear(await screen.findByRole('textbox', { name: KEYCLOAK_HOST.label }))
      await userEvent.type(hostInput(), OTHER_HAND_HOST)
      expect(hostInput()).toHaveValue(OTHER_HAND_HOST)
      await waitFor(() => expect(lastAnswers(fetchMock)).toEqual({ 'domain.base': BASE, 'host.keycloak': OTHER_HAND_HOST }))
    })

    const COLLISION = { ...DOMAIN_WARNING, rule: 'host-collision', severity: 'error' as const, message: 'Two components share a host.' }
    it.each<[string, Record<string, string>, readonly Finding[], boolean]>([
      ['hides a host whose feature is off', { 'domain.base': BASE }, [], false],
      ['shows a pinned host whose feature is off', { 'domain.base': BASE, 'host.keycloak': HAND_HOST }, [], true],
      ['shows a host whose feature is off while a finding names it', { 'domain.base': BASE }, [{ ...COLLISION, field: 'answers.host.keycloak' }], true],
      ['shows a host whose feature is off while a finding relates to it', { 'domain.base': BASE }, [{ ...COLLISION, related: 'answers.host.keycloak' }], true],
    ])('%s', async (_name, values, findings, visible) => {
      renderFoundations(withValues(values, OFF), { render: renderWithFindings([...findings]) })
      const hosts = await hostsGroup()
      if (visible) expect(await hosts.findByText(KEYCLOAK_HOST.label)).toBeInTheDocument()
      else {
        await pastDebounce()
        expect(hosts.queryByText(KEYCLOAK_HOST.label)).not.toBeInTheDocument()
      }
    })

    const VAULT_HOST: Foundation = { ...KEYCLOAK_HOST, id: 'host.vault', label: 'Vault host', default: 'vault.{{ .domain.base }}', features: [] }
    const WITH_VAULT = { foundations: () => ({ ...FOUNDATIONS, foundations: [...FOUNDATIONS.foundations, VAULT_HOST] }) }
    const VAULT_FIELD = answerFieldId(VAULT_HOST.id)
    it.each<[string, Record<string, string>, string, boolean, { values?: Record<string, string>; open?: FieldId[] }?]>([
      ['hides the Keycloak host on an external Keycloak although the issuer is stored on', { keycloak: 'external' }, KEYCLOAK_HOST.label, false],
      ['shows the Keycloak host on a bundled Keycloak', { keycloak: 'bundled' }, KEYCLOAK_HOST.label, true],
      ['hides the Vault host on an external Vault', { vault: 'external' }, VAULT_HOST.label, false],
      ['shows the Vault host on a bundled Vault', { vault: 'bundled' }, VAULT_HOST.label, true],
      // Its marker still counts as open, so the Review link must reach a field that can clear it.
      ['shows the Vault host on an external Vault while it is marked for later', { vault: 'external' }, VAULT_HOST.label, true, { open: [VAULT_FIELD] }],
      ['shows the Vault host on an external Vault while it is pinned', { vault: 'external' }, VAULT_HOST.label, true, { values: { [VAULT_HOST.id]: HAND_HOST } }],
    ])('%s', async (_name, modes, label, visible, extra = {}) => {
      const infrastructure = Object.fromEntries(Object.entries(modes).map(([dep, mode]) => [dep, { mode, answers: {} }]))
      const state = withValues({ 'domain.base': BASE, ...extra.values })
      renderFoundations({ ...state, open: extra.open ?? state.open, answers: { ...state.answers, infrastructure } }, WITH_VAULT, [KEYCLOAK, VAULT])
      const hosts = await hostsGroup()
      if (visible) {
        expect(await hosts.findByText(label)).toBeInTheDocument()
        for (const field of extra.open ?? []) expect(document.getElementById(fieldElementId(field))).not.toBeNull()
      } else {
        await pastDebounce()
        expect(hosts.queryByText(label)).not.toBeInTheDocument()
      }
    })

    it('shows and references every finding one rule anchors on a host, one per colliding pair', async () => {
      const pairs = ['answers.host.marketplace', 'answers.host.tmForumApi'].map((related, i) => ({
        ...COLLISION,
        field: 'answers.host.keycloak',
        related,
        message: `Collision ${i + 1}.`,
      }))
      renderFoundations(withValues({ 'domain.base': BASE, 'host.keycloak': HAND_HOST }), { render: renderWithFindings(pairs) })
      const hosts = await hostsGroup()
      for (const f of pairs) {
        expect(await hosts.findByText(new RegExp(f.message))).toBeInTheDocument()
        expect(hostInput()).toHaveAccessibleDescription(expect.stringContaining(f.message))
      }
    })
  })

  describe('findings', () => {
    const answered: AppState = { ...ON_FOUNDATIONS, answers: { ...ON_FOUNDATIONS.answers, values: { 'domain.base': BASE } } }
    const ON_TARGET = { ...DOMAIN_WARNING, rule: 'on-target', stage: StageId.Target, field: 'target.environment', message: 'Not on this stage.' }

    it('shows a finding under its field and keeps Next enabled', async () => {
      renderFoundations(answered, { render: renderWithFindings([DOMAIN_WARNING, ON_TARGET]) })
      const note = (await screen.findByText(new RegExp(DOMAIN_WARNING.message))).closest('p') as HTMLElement
      expect(note).toHaveTextContent(`Warning: ${DOMAIN_WARNING.message}`)
      expect(within(note).getByRole('link', { name: READ_MORE })).toHaveAttribute('href', repositoryDocUrl(DOMAIN_WARNING.doc))
      expect(await domainInput()).toHaveAccessibleDescription(expect.stringContaining(DOMAIN_WARNING.message))
      expect(screen.queryByText(ON_TARGET.message)).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: /^Next/ })).toBeEnabled()
    })

    it('drops the finding once a render no longer reports it', async () => {
      const warnOnBase = renderWithFindings([DOMAIN_WARNING])
      renderFoundations(answered, { render: (body) => ({ ...warnOnBase(body), findings: body.profile.answers?.['domain.base'] === BASE ? [DOMAIN_WARNING] : [] }) })
      await screen.findByText(new RegExp(DOMAIN_WARNING.message))
      await userEvent.type(await domainInput(), '.eu')
      await waitFor(() => expect(screen.queryByText(new RegExp(DOMAIN_WARNING.message))).not.toBeInTheDocument())
    })
  })

  describe('DID', () => {
    const withDID: FoundationFakes = { foundations: () => DID_FOUNDATIONS }
    const HAND_DID = 'did:web:hand.example.org'
    const methodGroup = () => screen.findByRole('group', { name: DID_METHOD.label })
    const didInput = () => screen.getByRole('textbox', { name: DID_VALUE.label })

    it('asks the method and the DID in the Organization panel, not among the hosts', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await methodGroup()
      const organization = within(panel('Organization'))
      expect(organization.getByRole('group', { name: DID_METHOD.label })).toBeInTheDocument()
      expect(organization.getByLabelText(DID_VALUE.label)).toHaveTextContent(DERIVED_PENDING)
      expect(within(screen.getByRole('group', { name: /Host names/ })).queryByText(DID_VALUE.label)).not.toBeInTheDocument()
    })

    it('shows each method with its note and checks the default while none is given', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      const group = within(await methodGroup())
      for (const o of DID_METHOD.options) {
        expect(group.getByRole('radio', { name: o.label })).toHaveAccessibleDescription(o.note)
      }
      expect(group.getByRole('radio', { name: 'did:web' })).toBeChecked()
    })

    it('derives the DID from the base domain with where it is used', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await userEvent.type(await domainInput(), BASE)
      const organization = within(panel('Organization'))
      expect(organization.getByLabelText(DID_VALUE.label)).toHaveTextContent(`did:web:${BASE}`)
      const used = organization.getByRole('button', { name: usedByText(DID_VALUE) })
      expect(used).toHaveTextContent('used by 3 values in 3 components')
      await userEvent.click(used)
      const list = screen.getByRole('list', { name: `Where ${DID_VALUE.label} is used` })
      expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual(DID_VALUE.targets.map((t) => t.path))
    })

    it('edits the DID from its derived value and resets it to derived', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await userEvent.type(await domainInput(), BASE)
      await userEvent.click(screen.getByRole('button', { name: `${EDIT_LABEL} ${DID_VALUE.label}` }))
      expect(didInput()).toHaveValue(`did:web:${BASE}`)
      expect(didInput()).toHaveFocus()
      await userEvent.clear(didInput())
      await userEvent.type(didInput(), HAND_DID)
      expect(didInput()).toHaveValue(HAND_DID)
      await userEvent.click(screen.getByRole('button', { name: RESET_LABEL }))
      expect(screen.queryByRole('textbox', { name: DID_VALUE.label })).not.toBeInTheDocument()
      expect(within(panel('Organization')).getByLabelText(DID_VALUE.label)).toHaveTextContent(`did:web:${BASE}`)
    })

    it('keeps the DID derived when Edit changes nothing, so it follows the domain', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await userEvent.type(await domainInput(), BASE)
      await userEvent.click(screen.getByRole('button', { name: `${EDIT_LABEL} ${DID_VALUE.label}` }))
      await userEvent.type(await domainInput(), '.eu')
      expect(didInput()).toHaveValue(`did:web:${BASE}.eu`)
    })

    it('drops the answer again when the derived value is typed back', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await userEvent.type(await domainInput(), BASE)
      await userEvent.click(screen.getByRole('button', { name: `${EDIT_LABEL} ${DID_VALUE.label}` }))
      await userEvent.type(didInput(), 'x')
      await userEvent.type(didInput(), '{Backspace}')
      await userEvent.type(await domainInput(), '.eu')
      expect(didInput()).toHaveValue(`did:web:${BASE}.eu`)
    })

    it('drops a DID the new method does not match and asks for one under did:key', async () => {
      const handSet: AppState = { ...ON_FOUNDATIONS, answers: { ...ON_FOUNDATIONS.answers, values: { 'domain.base': BASE, 'did.value': HAND_DID } } }
      renderFoundations(handSet, withDID)
      const group = within(await methodGroup())
      expect(didInput()).toHaveValue(HAND_DID)
      await userEvent.click(group.getByRole('radio', { name: 'did:key' }))
      expect(didInput()).toHaveValue('')
      expect(screen.queryByRole('button', { name: RESET_LABEL })).not.toBeInTheDocument()
      await userEvent.click(group.getByRole('radio', { name: 'did:web' }))
      expect(within(panel('Organization')).getByLabelText(DID_VALUE.label)).toHaveTextContent(`did:web:${BASE}`)
    })

    it('ends an edit when the method switches away, so switching back shows the derived DID', async () => {
      renderFoundations(ON_FOUNDATIONS, withDID)
      await userEvent.type(await domainInput(), BASE)
      await userEvent.click(screen.getByRole('button', { name: `${EDIT_LABEL} ${DID_VALUE.label}` }))
      const group = within(screen.getByRole('group', { name: DID_METHOD.label }))
      await userEvent.click(group.getByRole('radio', { name: 'did:key' }))
      await userEvent.click(group.getByRole('radio', { name: 'did:web' }))
      expect(screen.queryByRole('textbox', { name: DID_VALUE.label })).not.toBeInTheDocument()
      expect(within(panel('Organization')).getByLabelText(DID_VALUE.label)).toHaveTextContent(`did:web:${BASE}`)
    })

    it('shows a finding on the method under the method', async () => {
      const keyInProduction = { ...DOMAIN_WARNING, rule: 'production-did-key', field: 'answers.did.method', message: 'did:key in production.' }
      const answered: AppState = { ...ON_FOUNDATIONS, answers: { ...ON_FOUNDATIONS.answers, values: { 'domain.base': BASE } } }
      renderFoundations(answered, { ...withDID, render: renderWithFindings([keyInProduction]) })
      const group = within(await methodGroup())
      expect(await group.findByText(new RegExp(keyInProduction.message))).toBeInTheDocument()
      expect(screen.getByRole('group', { name: DID_METHOD.label })).toHaveAccessibleDescription(expect.stringContaining(keyInProduction.message))
    })
  })
})
