/** Review's Generate action: save first, the overwrite question, the write's outcome, the 409 path and held answers. */
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { REASON_OUTPUT_EXISTS, type GenerateResult } from '../api/generate'
import type { LoadReport } from '../api/load'
import type { ProfileResponse } from '../api/profile'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { Environment, TargetType } from '../state/answers'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { DEFAULT_DIR, FOUNDATIONS, GENERATE_NOTE, mockApi, REPORT, type GenerateBody, type Refused, type SaveBody } from '../test/api'
import {
  conflictText,
  GENERATE_FAILED,
  GENERATE_LABEL,
  HELD_HEADING,
  OPEN_OTHER,
  OUTPUT_LABEL,
  OVERWRITE_CANCEL,
  OVERWRITE_CONFIRM,
  OVERWRITE_TITLE,
  overwriteText,
  PROFILE_REPOINTED,
  RETIRED_HEADING,
  writtenText,
} from './validationText'

const HTTP_CONFLICT = 409
const PROFILE_PATH = '/srv/dsc/provider.dscprofile.yaml'
/** Where Generate writes by default once REPORT is loaded next to PROFILE_PATH. */
const LOADED_OUTPUT = '/srv/dsc/provider.yaml'
const WRITTEN_SHA = 'c'.repeat(64)
const RETIRED = 'did.enabled'
const HELD = 'identity.did.enabled'
const OTHER_EXISTS = '/srv/dsc/other.yaml: output exists and is not the loaded values file; choose another path or load it first'
const SOURCE_CHANGED = '/srv/dsc/provider.yaml: the loaded values file changed on disk since it was loaded; load it again'
const SAVE_NOTE = 'overrides will not be restored on reopen: provider.yaml is not next to the profile'

/** A store whose answers are valid, so the gate passes and Generate is enabled. */
const ANSWERED: Partial<AppState> = {
  answers: {
    infrastructure: {},
    values: { 'domain.base': 'acme.org' },
    role: 'provider',
    features: {},
    target: { ...initialState.answers.target, type: TargetType.File, namespace: 'provider', releaseName: 'provider', chartVersion: '10.16.0', environment: Environment.Production },
  },
  foundations: FOUNDATIONS.foundations,
}

type Generate = (body: GenerateBody) => GenerateResult | Refused

/** A write that repoints the profile at the written file and retires one key. */
const repointing: Generate = (body) => ({
  path: body.output,
  retired: [RETIRED],
  findings: [],
  profileUpdated: true,
  sourceSha256: WRITTEN_SHA,
  profile: { ...body.profile, source: { file: REPORT.source, root: '', sha256: WRITTEN_SHA } },
})

function renderGenerate(generate?: Generate, more: Partial<AppState> = {}, open?: (path: string) => ProfileResponse | number, notes: string[] = []) {
  const saves: SaveBody[] = []
  const writes: GenerateBody[] = []
  mockApi(
    undefined,
    undefined,
    undefined,
    {
      save: (body) => {
        saves.push(body)
        return { path: body.path, profile: body.profile, notes }
      },
      ...(open && { open }),
    },
    {},
    {},
    {
      generate: (body) => {
        writes.push(body)
        return generate ? generate(body) : { path: body.output, retired: [], findings: [], profileUpdated: false, note: GENERATE_NOTE }
      },
    },
  )
  render(
    <StoreProvider initial={{ ...initialState, entered: true, stage: StageId.Review, visited: [StageId.Review], ...ANSWERED, ...more }}>
      <Chrome stages={STAGES} />
    </StoreProvider>,
  )
  return { saves, writes }
}

async function clickGenerate() {
  const button = screen.getByRole('button', { name: GENERATE_LABEL })
  await waitFor(() => expect(button).toBeEnabled())
  await userEvent.click(button)
}

const rail = () => screen.getByRole('navigation', { name: 'Stages' })

describe('ReviewGenerate', () => {
  it('saves an unsaved profile through the dialog, then writes values.yaml next to it', async () => {
    const { saves, writes } = renderGenerate()
    await clickGenerate()
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Save profile' })).getByRole('button', { name: 'Save' }))
    const profilePath = `${DEFAULT_DIR}/provider.dscprofile.yaml`
    expect(await screen.findByText(new RegExp(writtenText(`${DEFAULT_DIR}/values.yaml`)))).toBeInTheDocument()
    expect(saves).toMatchObject([{ path: profilePath }])
    expect(writes).toMatchObject([{ profilePath, output: `${DEFAULT_DIR}/values.yaml` }])
    expect(screen.getByText(GENERATE_NOTE)).toBeInTheDocument()
    expect(screen.queryByText(new RegExp(PROFILE_REPOINTED))).toBeNull()
  })

  it('writes nothing when the save dialog closes without saving', async () => {
    const { writes } = renderGenerate()
    await clickGenerate()
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Save profile' })).getByRole('button', { name: 'Cancel' }))
    await userEvent.click(screen.getByRole('button', { name: GENERATE_LABEL }))
    await userEvent.click(within(await screen.findByRole('dialog', { name: 'Save profile' })).getByRole('button', { name: 'Save' }))
    await screen.findByText(new RegExp(writtenText(`${DEFAULT_DIR}/values.yaml`)))
    expect(writes).toHaveLength(1)
  })

  it.each<[string, string | undefined]>([
    ['the default path', undefined],
    ['a typed path that cleans to it', '/srv/dsc/./sub/../provider.yaml/'],
  ])('asks before overwriting the loaded file at %s', async (_, typed) => {
    const { saves, writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH, loaded: REPORT })
    const output = screen.getByLabelText(OUTPUT_LABEL)
    expect(output).toHaveValue(LOADED_OUTPUT)
    if (typed) {
      await userEvent.clear(output)
      await userEvent.type(output, typed)
    }
    await clickGenerate()
    const confirm = await screen.findByRole('dialog', { name: OVERWRITE_TITLE })
    expect(confirm).toHaveTextContent(overwriteText(typed ?? LOADED_OUTPUT))
    expect(saves).toMatchObject([{ path: PROFILE_PATH, overwrite: true }])
    await userEvent.click(within(confirm).getByRole('button', { name: OVERWRITE_CANCEL }))
    expect(writes).toHaveLength(0)
    await userEvent.click(screen.getByRole('button', { name: GENERATE_LABEL }))
    await userEvent.click(within(await screen.findByRole('dialog', { name: OVERWRITE_TITLE })).getByRole('button', { name: OVERWRITE_CONFIRM }))
    await waitFor(() => expect(writes).toMatchObject([{ profilePath: PROFILE_PATH, output: typed ?? LOADED_OUTPUT }]))
  })

  it('writes another path without asking', async () => {
    const { writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH, loaded: REPORT })
    const output = screen.getByLabelText(OUTPUT_LABEL)
    await userEvent.clear(output)
    await userEvent.type(output, '/srv/dsc/other.yaml')
    await clickGenerate()
    await waitFor(() => expect(writes).toMatchObject([{ output: '/srv/dsc/other.yaml' }]))
    expect(screen.queryByRole('dialog', { name: OVERWRITE_TITLE })).toBeNull()
  })

  it('follows a repointed profile: retired keys, the reopened held answers, and the profile still counts as saved', async () => {
    const opened: ProfileResponse = { path: PROFILE_PATH, profile: { format: 1 } as ProfileResponse['profile'], report: { ...REPORT, sha256: WRITTEN_SHA }, notes: [], heldAnswers: [HELD] }
    renderGenerate(repointing, { profilePath: PROFILE_PATH }, () => opened)
    await clickGenerate()
    const written = await screen.findByText(new RegExp(PROFILE_REPOINTED))
    expect(written).toHaveTextContent(writtenText('/srv/dsc/values.yaml'))
    const outcome = within(written.closest('[role="status"]') as HTMLElement)
    expect(outcome.getByRole('heading', { name: RETIRED_HEADING })).toBeInTheDocument()
    expect(outcome.getByText(RETIRED)).toBeInTheDocument()
    const held = (await screen.findByRole('heading', { level: 3, name: HELD_HEADING })).closest('.panel') as HTMLElement
    expect(within(held).getByText(HELD)).toBeInTheDocument()
    expect(await within(rail()).findByRole('status')).toHaveTextContent('Saved provider')
  })

  it.each<[string, Refused, boolean]>([
    ['another existing file offers Open', { status: HTTP_CONFLICT, body: { error: OTHER_EXISTS, reason: REASON_OUTPUT_EXISTS } }, true],
    ['a source changed on disk shows only the server message', { status: HTTP_CONFLICT, body: { error: SOURCE_CHANGED } }, false],
  ])('on a 409, %s', async (_, refusal, offered) => {
    renderGenerate(() => refusal, { profilePath: PROFILE_PATH })
    await clickGenerate()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(`${GENERATE_FAILED}: ${String(refusal.body.error)}`)
    expect(alert.textContent?.includes(conflictText(PROFILE_PATH))).toBe(offered)
    expect(within(alert).queryByRole('button', { name: OPEN_OTHER }) !== null).toBe(offered)
  })

  it('writes only once the notes of the save are closed', async () => {
    const { writes } = renderGenerate(undefined, {}, undefined, [SAVE_NOTE])
    await clickGenerate()
    const save = await screen.findByRole('dialog', { name: 'Save profile' })
    await userEvent.click(within(save).getByRole('button', { name: 'Save' }))
    await within(save).findByText(SAVE_NOTE)
    expect(writes).toHaveLength(0)
    await userEvent.click(within(save).getByRole('button', { name: 'Done' }))
    await waitFor(() => expect(writes).toHaveLength(1))
    expect(screen.queryByRole('dialog', { name: 'Save profile' })).toBeNull()
  })

  it.each<[string, readonly string[] | undefined, boolean]>([
    ['lists the answers an open held', [HELD], true],
    ['shows nothing without held answers', [], false],
    ['shows nothing before an open', undefined, false],
  ])('%s', (_, heldAnswers, shown) => {
    const loaded: LoadReport = REPORT
    renderGenerate(undefined, { loaded, heldAnswers: heldAnswers && [...heldAnswers] })
    const heading = screen.queryByRole('heading', { level: 3, name: HELD_HEADING })
    expect(heading !== null).toBe(shown)
    if (heading) expect(within(heading.closest('.panel') as HTMLElement).getByText(HELD)).toBeInTheDocument()
  })
})
