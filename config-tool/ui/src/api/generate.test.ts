import { describe, expect, it } from 'vitest'
import { initialState } from '../state/reducer'
import { mockApi, type GenerateBody } from '../test/api'
import { generateBundle, isLoadedSource, samePath } from './generate'
import { dirName, toProfile } from './profile'

const PROFILE_PATH = '/home/me/dsc/connector.dscprofile.yaml'
const SOURCE = 'provider.yaml'

describe('api/generate', () => {
  it.each<[string, string, string]>([
    ['a file under a directory', '/home/me/dsc/connector.dscprofile.yaml', '/home/me/dsc'],
    ['a file in the root', '/connector.dscprofile.yaml', '/'],
    ['a Windows path', 'C:\\Users\\me\\connector.dscprofile.yaml', 'C:\\Users\\me'],
    ['a file in a Windows drive root', 'C:\\connector.dscprofile.yaml', 'C:\\'],
    ['a bare name', 'connector.dscprofile.yaml', ''],
  ])('takes the directory of %s', (_, path, want) => {
    expect(dirName(path)).toBe(want)
  })

  it('never takes a path for the loaded file while unsaved, because the browser does not know its folder', () => {
    expect(isLoadedSource(SOURCE, undefined, SOURCE)).toBe(false)
  })

  it.each<[string, string, string, string | undefined, boolean]>([
    ['the default path', '/home/me/dsc/provider.yaml', PROFILE_PATH, SOURCE, true],
    ['a dot segment', '/home/me/dsc/./provider.yaml', PROFILE_PATH, SOURCE, true],
    ['a parent segment', '/home/me/other/../dsc/provider.yaml', PROFILE_PATH, SOURCE, true],
    ['doubled and trailing separators', '/home/me//dsc/provider.yaml/', PROFILE_PATH, SOURCE, true],
    ['another case on Windows', 'c:\\DSC\\Provider.yaml', 'C:\\dsc\\connector.dscprofile.yaml', SOURCE, true],
    ['forward slashes on Windows', 'C:/dsc/provider.yaml', 'C:\\dsc\\connector.dscprofile.yaml', SOURCE, true],
    ['another case off Windows', '/home/me/dsc/Provider.yaml', PROFILE_PATH, SOURCE, false],
    ['another file', '/home/me/dsc/values.yaml', PROFILE_PATH, SOURCE, false],
    ['the same name elsewhere', '/home/me/provider.yaml', PROFILE_PATH, SOURCE, false],
    ['no load', '/home/me/dsc/values.yaml', PROFILE_PATH, undefined, false],
  ])('recognises the loaded file through %s', (_, output, profilePath, loaded, want) => {
    expect(isLoadedSource(output, profilePath, loaded)).toBe(want)
  })

  it.each<[string, string, string, boolean]>([
    ['the same spelling', '/home/me/dsc', '/home/me/dsc', true],
    ['a trailing separator', '/home/me/dsc/', '/home/me/dsc', true],
    ['a parent segment', '/home/me/other/../dsc', '/home/me/dsc', true],
    ['another case on Windows', 'c:\\DSC', 'C:\\dsc', true],
    ['another directory', '/home/me/other', '/home/me/dsc', false],
  ])('compares directories through %s', (_, a, b, want) => {
    expect(samePath(a, b)).toBe(want)
  })

  it('posts the profile, the session path, the directory and the held load', async () => {
    const fetchMock = mockApi()
    const profile = toProfile(initialState)
    const dir = '/home/me/dsc'
    await generateBundle({ profile, sourceSha256: 'a'.repeat(64), profilePath: PROFILE_PATH, dir })
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/generate')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual<GenerateBody>({ profile, sourceSha256: 'a'.repeat(64), profilePath: PROFILE_PATH, dir })
  })

  it('sends overwrite only once confirmed and no profile path while unsaved', async () => {
    const fetchMock = mockApi()
    const profile = toProfile(initialState)
    await generateBundle({ profile, dir: '/home/me/dsc', overwrite: true })
    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(JSON.parse(String(init.body))).toEqual<GenerateBody>({ profile, dir: '/home/me/dsc', overwrite: true })
  })
})
