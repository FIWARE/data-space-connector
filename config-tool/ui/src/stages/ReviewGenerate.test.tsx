/** Review's Generate action: the bundle directory and names, the save-as note, the questions, the outcome and the 409s. */
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { REASON_BUNDLE_EXISTS, REASON_OUTPUT_EXISTS, type GenerateResult } from '../api/generate'
import type { LoadReport } from '../api/load'
import type { ProfileResponse, RecentProfiles } from '../api/profile'
import type { BundleNames } from '../api/render'
import { Chrome } from '../chrome/Chrome'
import { STAGES } from '../stages'
import { Environment, TargetType } from '../state/answers'
import { initialState, type AppState } from '../state/reducer'
import { StageId } from '../state/stageIds'
import { StoreProvider } from '../state/store'
import { bundleWritten, DEFAULT_DIR, FOUNDATIONS, mockApi, renderWithFindings, REPORT, type GenerateBody, type Refused, type SaveBody } from '../test/api'
import {
  BUNDLE_EXISTS_CONFIRM,
  BUNDLE_EXISTS_TITLE,
  BUNDLE_FILES_LABEL,
  conflictText,
  FILE_ACTION,
  GENERATE_FAILED,
  GENERATE_LABEL,
  GENERATE_NO_DIR,
  GENERATE_UNNAMED_FAILED,
  HELD_HEADING,
  OPEN_OTHER,
  otherDirText,
  OUTPUT_LABEL,
  OVERWRITE_CANCEL,
  OVERWRITE_CONFIRM,
  OVERWRITE_TITLE,
  overwriteText,
  RETIRED_HEADING,
  unsavedLoadedHint,
  WRITTEN_HEADING,
} from './validationText'

const HTTP_CONFLICT = 409
const HTTP_SERVER_ERROR = 500
const PROFILE_DIR = '/srv/dsc'
const PROFILE_PATH = `${PROFILE_DIR}/provider.dscprofile.yaml`
const OTHER_DIR = '/srv/other'
/** Names no client rule would derive, so a test sees whether the UI shows the render's names verbatim. */
const NAMES: BundleNames = { values: 'provider.yaml', profile: 'acme-edge.dscprofile.yaml', nextSteps: 'NEXT_STEPS.md' }
const WRITTEN_SHA = 'c'.repeat(64)
const RETIRED = 'did.enabled'
const HELD = 'identity.did.enabled'
const OTHER_EXISTS = '/srv/dsc/values.yaml: output exists and is not the loaded values file; choose another path or load it first'
const SOURCE_CHANGED = '/srv/dsc/provider.yaml: the loaded values file changed on disk since it was loaded; load it again'
const UNSAVED_EXISTING = '/home/user/dsc/provider.yaml: output exists; save the profile beside the loaded file first, or choose another path'
const FOREIGN = [`${PROFILE_DIR}/acme-edge.dscprofile.yaml`, `${PROFILE_DIR}/NEXT_STEPS.md`]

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

/** A bundle write of NAMES that retires one key and replaces the NEXT_STEPS.md it wrote before. */
const regenerating: Generate = (body) => {
  const written = bundleWritten(body)
  const at = (name: string) => `${body.dir}/${name}`
  return {
    ...written,
    path: at(NAMES.values),
    retired: [RETIRED],
    sourceSha256: WRITTEN_SHA,
    profile: { ...body.profile, source: { file: NAMES.values, root: '', sha256: WRITTEN_SHA } },
    files: [
      { kind: 'nextSteps', path: at(NAMES.nextSteps), action: 'replaced' },
      { kind: 'values', path: at(NAMES.values), action: 'replaced' },
      { kind: 'profile', path: at(NAMES.profile), action: 'replaced' },
    ],
    profilePath: at(NAMES.profile),
  }
}

/** Mounts Review with a render that names NAMES (`recent` replaces the fake recent list, `renderStatus` fails the render);
 *  returns every save and write the server received. */
function renderGenerate(
  generate?: Generate,
  more: Partial<AppState> = {},
  open?: (path: string) => ProfileResponse | number,
  recent?: (params: URLSearchParams) => RecentProfiles | number,
  renderStatus?: number,
) {
  const saves: SaveBody[] = []
  const writes: GenerateBody[] = []
  const rendered = renderWithFindings([])
  mockApi(
    undefined,
    undefined,
    undefined,
    {
      save: (body) => {
        saves.push(body)
        return { path: body.path, profile: body.profile, notes: [] }
      },
      ...(open && { open }),
      ...(recent && { recent }),
    },
    {},
    {},
    {
      render: (body) => renderStatus ?? { ...rendered(body), bundleNames: NAMES },
      generate: (body) => {
        writes.push(body)
        return (generate ?? bundleWritten)(body)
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

async function typeDir(dir: string) {
  const field = screen.getByLabelText(OUTPUT_LABEL)
  await userEvent.clear(field)
  await userEvent.type(field, dir)
}

const rail = () => screen.getByRole('navigation', { name: 'Stages' })
const outcome = async () => within((await screen.findByText(WRITTEN_HEADING)).closest('[role="status"]') as HTMLElement)

describe('ReviewGenerate', () => {
  it.each<[string, string | undefined, string]>([
    ['the profile’s folder', PROFILE_PATH, PROFILE_DIR],
    ['the recent default folder while unsaved', undefined, DEFAULT_DIR],
  ])('defaults the directory to %s', async (_, profilePath, want) => {
    renderGenerate(undefined, { profilePath })
    await waitFor(() => expect(screen.getByLabelText(OUTPUT_LABEL)).toHaveValue(want))
  })

  it('shows the render’s bundle names verbatim', async () => {
    renderGenerate(undefined, { profilePath: PROFILE_PATH })
    const files = await screen.findByRole('list', { name: BUNDLE_FILES_LABEL })
    expect(within(files).getAllByRole('listitem').map((item) => item.textContent)).toEqual([NAMES.values, NAMES.profile, NAMES.nextSteps])
  })

  it.each<[string, string | undefined, string | undefined, boolean]>([
    ['notes a save-as into another folder', PROFILE_PATH, OTHER_DIR, true],
    ['says nothing in the profile’s own folder', PROFILE_PATH, `${PROFILE_DIR}/`, false],
    ['says nothing while unsaved', undefined, OTHER_DIR, false],
  ])('%s', async (_, profilePath, dir, shown) => {
    renderGenerate(undefined, { profilePath })
    if (dir) await typeDir(dir)
    // The note's text before the path, so no note at all matches, whichever profile it would name.
    const full = otherDirText(PROFILE_PATH)
    const prefix = full.slice(0, full.indexOf(PROFILE_PATH))
    expect(screen.queryByText((text) => text.startsWith(prefix)) !== null).toBe(shown)
  })

  it('holds Generate back until a folder is given when the recent list fails', async () => {
    const { writes } = renderGenerate(undefined, {}, undefined, () => HTTP_SERVER_ERROR)
    const generate = screen.getByRole('button', { name: GENERATE_LABEL })
    await screen.findByRole('list', { name: BUNDLE_FILES_LABEL })
    await waitFor(() => expect(generate).toHaveAttribute('title', GENERATE_NO_DIR))
    expect(generate).toBeDisabled()
    expect(screen.getByLabelText(OUTPUT_LABEL)).toHaveValue('')
    await typeDir(OTHER_DIR)
    await clickGenerate()
    await waitFor(() => expect(writes).toMatchObject([{ dir: OTHER_DIR }]))
  })

  it('says the file names could not be computed when the render fails', async () => {
    const { writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH }, undefined, undefined, HTTP_SERVER_ERROR)
    const generate = screen.getByRole('button', { name: GENERATE_LABEL })
    await waitFor(() => expect(generate).toHaveAttribute('title', GENERATE_UNNAMED_FAILED))
    expect(generate).toBeDisabled()
    expect(screen.queryByRole('list', { name: BUNDLE_FILES_LABEL })).toBeNull()
    expect(writes).toEqual([])
  })

  it('writes an unsaved profile with the bundle, without asking for a Save first', async () => {
    const { saves, writes } = renderGenerate()
    await clickGenerate()
    await screen.findByText(WRITTEN_HEADING)
    expect(screen.queryByRole('dialog', { name: 'Save profile' })).toBeNull()
    expect(saves).toHaveLength(0)
    expect(writes).toMatchObject([{ dir: DEFAULT_DIR }])
    expect(writes.map((write) => write.profilePath)).toEqual([undefined])
  })

  it('tells an unsaved session that replacing its loaded file needs a Save beside it, and offers neither Open nor Replace', async () => {
    renderGenerate(() => ({ status: HTTP_CONFLICT, body: { error: UNSAVED_EXISTING } }), { loaded: REPORT })
    expect(await screen.findByText(unsavedLoadedHint(NAMES.values))).toBeInTheDocument()
    await clickGenerate()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(`${GENERATE_FAILED}: ${UNSAVED_EXISTING}`)
    expect(within(alert).queryByRole('button', { name: OPEN_OTHER })).toBeNull()
    expect(screen.queryByRole('dialog', { name: BUNDLE_EXISTS_TITLE })).toBeNull()
  })

  it('lists the three written files, adopts the written profile and counts it as saved', async () => {
    const { writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH })
    await typeDir(OTHER_DIR)
    await clickGenerate()
    const written = await outcome()
    const files = within(written.getByRole('list', { name: WRITTEN_HEADING })).getAllByRole('listitem')
    expect(files.map((item) => item.textContent)).toEqual([
      `${FILE_ACTION.created} ${OTHER_DIR}/NEXT_STEPS.md`,
      `${FILE_ACTION.created} ${OTHER_DIR}/values.yaml`,
      `${FILE_ACTION.created} ${OTHER_DIR}/provider.dscprofile.yaml`,
    ])
    expect(await within(rail()).findByRole('status')).toHaveTextContent('Saved provider')
    await clickGenerate()
    await waitFor(() => expect(writes).toHaveLength(2))
    expect(writes[1]).toMatchObject({ profilePath: `${OTHER_DIR}/provider.dscprofile.yaml`, dir: OTHER_DIR })
  })

  it('regenerates over its own files without a question: retired keys, the reopened held answers, replaced files', async () => {
    const opened: ProfileResponse = { path: PROFILE_PATH, profile: { format: 1 } as ProfileResponse['profile'], report: { ...REPORT, sha256: WRITTEN_SHA }, notes: [], heldAnswers: [HELD] }
    renderGenerate(regenerating, { profilePath: PROFILE_PATH }, () => opened)
    await clickGenerate()
    const written = await outcome()
    expect(written.getByText(`${PROFILE_DIR}/NEXT_STEPS.md`).closest('li')).toHaveTextContent(FILE_ACTION.replaced)
    expect(written.getByRole('heading', { name: RETIRED_HEADING })).toBeInTheDocument()
    expect(written.getByText(RETIRED)).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).toBeNull()
    const held = (await screen.findByRole('heading', { level: 3, name: HELD_HEADING })).closest('.panel') as HTMLElement
    expect(within(held).getByText(HELD)).toBeInTheDocument()
  })

  it('lists foreign files on bundle-exists and retries with overwrite after Replace', async () => {
    const { writes } = renderGenerate(
      (body) => (body.overwrite ? bundleWritten(body) : { status: HTTP_CONFLICT, body: { error: 'bundle exists', reason: REASON_BUNDLE_EXISTS, paths: FOREIGN } }),
      { profilePath: PROFILE_PATH },
    )
    await clickGenerate()
    const confirm = await screen.findByRole('dialog', { name: BUNDLE_EXISTS_TITLE })
    for (const path of FOREIGN) expect(within(confirm).getByText(path)).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
    await userEvent.click(within(confirm).getByRole('button', { name: BUNDLE_EXISTS_CONFIRM }))
    await screen.findByText(WRITTEN_HEADING)
    expect(writes.map((write) => write.overwrite)).toEqual([undefined, true])
    expect(screen.queryByRole('dialog', { name: BUNDLE_EXISTS_TITLE })).toBeNull()
  })

  it('writes nothing more when bundle-exists is cancelled', async () => {
    const { writes } = renderGenerate(() => ({ status: HTTP_CONFLICT, body: { error: 'bundle exists', reason: REASON_BUNDLE_EXISTS, paths: FOREIGN } }), { profilePath: PROFILE_PATH })
    await clickGenerate()
    const confirm = await screen.findByRole('dialog', { name: BUNDLE_EXISTS_TITLE })
    await userEvent.click(within(confirm).getByRole('button', { name: OVERWRITE_CANCEL }))
    expect(screen.queryByRole('dialog', { name: BUNDLE_EXISTS_TITLE })).toBeNull()
    expect(writes).toHaveLength(1)
  })

  it.each<[string, string | undefined]>([
    ['the profile’s folder', undefined],
    ['a typed folder that cleans to it', '/srv/other/../dsc/.'],
  ])('asks before overwriting the loaded file in %s', async (_, typed) => {
    const { writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH, loaded: REPORT })
    if (typed) await typeDir(typed)
    await clickGenerate()
    const confirm = await screen.findByRole('dialog', { name: OVERWRITE_TITLE })
    expect(confirm).toHaveTextContent(overwriteText(`${typed ?? PROFILE_DIR}/${NAMES.values}`))
    await userEvent.click(within(confirm).getByRole('button', { name: OVERWRITE_CANCEL }))
    expect(writes).toHaveLength(0)
    await userEvent.click(screen.getByRole('button', { name: GENERATE_LABEL }))
    await userEvent.click(within(await screen.findByRole('dialog', { name: OVERWRITE_TITLE })).getByRole('button', { name: OVERWRITE_CONFIRM }))
    await waitFor(() => expect(writes).toMatchObject([{ profilePath: PROFILE_PATH, dir: typed ?? PROFILE_DIR }]))
  })

  it('writes into another folder without asking', async () => {
    const { writes } = renderGenerate(undefined, { profilePath: PROFILE_PATH, loaded: REPORT })
    await typeDir(OTHER_DIR)
    await clickGenerate()
    await waitFor(() => expect(writes).toMatchObject([{ dir: OTHER_DIR }]))
    expect(screen.queryByRole('dialog', { name: OVERWRITE_TITLE })).toBeNull()
  })

  it.each<[string, Refused, boolean]>([
    ['another existing values file offers Open', { status: HTTP_CONFLICT, body: { error: OTHER_EXISTS, reason: REASON_OUTPUT_EXISTS } }, true],
    ['a source changed on disk shows only the server message', { status: HTTP_CONFLICT, body: { error: SOURCE_CHANGED } }, false],
  ])('on a 409, %s', async (_, refusal, offered) => {
    renderGenerate(() => refusal, { profilePath: PROFILE_PATH })
    await clickGenerate()
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(`${GENERATE_FAILED}: ${String(refusal.body.error)}`)
    expect(alert.textContent?.includes(conflictText(PROFILE_PATH))).toBe(offered)
    expect(within(alert).queryByRole('button', { name: OPEN_OTHER }) !== null).toBe(offered)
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
