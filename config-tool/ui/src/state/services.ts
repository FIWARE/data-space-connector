/** The services table (ADR 0046): effective rows over the seeds and the format checks `model.CompiledServices.CheckTable` runs. */
import type { ServiceCredential, ServiceRowAnswer, ServicesOffer } from '../api/configuration'
import type { AnswerValue } from './answers'

/** Longest service id, `maxServiceID` in Go: a DNS label in the verifier's service URL. */
export const MAX_SERVICE_ID = 63
/** Longest address host, `maxHostnameLength` in Go. */
export const MAX_HOSTNAME = 253
export const MIN_PORT = 1
export const MAX_PORT = 65535
/** The public path a row takes when it sets none. */
export const DEFAULT_SERVICE_PATH = '/*'

const SERVICE_ID = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
const HOSTNAME = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$/
const ADDRESS_PATH = /^(\/[A-Za-z0-9._~-]+)+$/
const PUBLIC_PATH = /^(\/[A-Za-z0-9._~-]+)*\/\*$/
const SCOPE_NAME = /^[A-Za-z0-9._~-]+( [A-Za-z0-9._~-]+)*$/

export const MSG_TABLE = 'must be a list of services'
export const MSG_ID = `id must be lowercase letters, digits and '-', at most ${MAX_SERVICE_ID} characters`
export const MSG_DUPLICATE_ID = 'id repeats an earlier service'
export const MSG_ADDRESS_HOST = "address host must be a service host such as svc or svc.namespace: lowercase letters, digits, '-' and '.'"
export const MSG_PORT = `port must be an integer from ${MIN_PORT} to ${MAX_PORT}`
export const MSG_ADDRESS_PATH = "path prefix must be empty or /<segments> without a trailing '/', of letters, digits, '.', '_', '~' and '-'"
export const MSG_PATH = "path must be /* or /<segments>/*, of letters, digits, '.', '_', '~' and '-'"
export const MSG_PUBLIC_HOST = 'public host must be one of the allowed hosts'
export const MSG_HOST_TAKEN = 'public host is already taken by another service'
export const MSG_SCOPES = 'needs at least one scope'
export const MSG_SCOPE_NAME = "scope name must be words of letters, digits, '.', '_', '~' and '-'"
export const MSG_DUPLICATE_SCOPE = 'scope repeats an earlier scope'
export const MSG_CREDENTIALS = 'each scope needs at least one credential type'
export const MSG_SEED_ID = 'id is taken by a seeded service'
export const MSG_SEED_FEATURE = 'an edited seeded service keeps the feature of its seed'
export const MSG_OWN_FEATURE = 'an own service needs the own services feature'
export const MSG_REMOVED_OWN = 'only a seeded service can be removed'

/** How a row came to be, mirroring `render.ServiceSeeded`/`ServiceEdited`/`ServiceOwn`. */
export type ServiceKind = 'seeded' | 'edited' | 'own'

/** One row in effect: the stored row when there is one, else its seed. `index` is its position in the answer, -1 for a seed. */
export interface EffectiveRow {
  row: ServiceRowAnswer
  kind: ServiceKind
  index: number
}

/** The answer's rows; anything that is no list of mappings is none. */
export function storedRows(value: AnswerValue | undefined): ServiceRowAnswer[] {
  if (!Array.isArray(value)) return []
  return value.filter((r): r is ServiceRowAnswer => typeof r === 'object' && r !== null && 'id' in r)
}

// Whether stored `row` edits or removes a seed. An own row that reuses a seed's id is none: it stays an own row, in
// place, and checkServiceTable refuses its id.
function editsSeed(offer: ServicesOffer, row: ServiceRowAnswer): boolean {
  return offer.seeds.some((s) => s.row.id === row.id) && (row.removed === true || row.feature !== offer.ownFeature)
}

/** The rows in effect in bundle order, as `render.EffectiveServices`: seeds overlaid by stored rows, then own rows. */
export function effectiveRows(offer: ServicesOffer, stored: readonly ServiceRowAnswer[]): EffectiveRow[] {
  const out: EffectiveRow[] = []
  for (const seed of offer.seeds) {
    const index = stored.findIndex((r) => r.id === seed.row.id && editsSeed(offer, r))
    const edit = stored[index]
    if (!edit) out.push({ row: seed.row, kind: 'seeded', index: -1 })
    else if (!edit.removed) out.push({ row: edit, kind: 'edited', index })
  }
  stored.forEach((row, index) => editsSeed(offer, row) || out.push({ row, kind: 'own', index }))
  return out
}

/** The ids of the seeds a stored row removed. */
export function removedSeeds(offer: ServicesOffer, stored: readonly ServiceRowAnswer[]): string[] {
  return offer.seeds.filter((s) => stored.some((r) => r.id === s.row.id && r.removed)).map((s) => s.row.id)
}

/** The allowed hosts no row in effect but `except` takes; a seed that is not removed keeps its host. */
export function freeHosts(offer: ServicesOffer, rows: readonly EffectiveRow[], except?: string): string[] {
  const taken = new Set(rows.filter((r) => r.row.id !== except).map((r) => r.row.publicHost))
  return offer.hosts.map((h) => h.id).filter((h) => !taken.has(h))
}

/** Why one row is invalid; undefined when it is fine. */
export function checkServiceRow(row: ServiceRowAnswer): string | undefined {
  if (row.id.length > MAX_SERVICE_ID || !SERVICE_ID.test(row.id)) return MSG_ID
  if (row.removed) return undefined
  const a = row.address
  if (!a || a.host.length > MAX_HOSTNAME || !HOSTNAME.test(a.host)) return MSG_ADDRESS_HOST
  if (a.port === undefined || !Number.isInteger(a.port) || a.port < MIN_PORT || a.port > MAX_PORT) return MSG_PORT
  if (a.path !== undefined && a.path !== '' && !ADDRESS_PATH.test(a.path)) return MSG_ADDRESS_PATH
  if (row.path !== undefined && !PUBLIC_PATH.test(row.path)) return MSG_PATH
  const scopes = row.scopes ?? []
  if (scopes.length === 0) return MSG_SCOPES
  const names = new Set<string>()
  for (const s of scopes) {
    if (!SCOPE_NAME.test(s.name)) return MSG_SCOPE_NAME
    if (names.has(s.name)) return MSG_DUPLICATE_SCOPE
    names.add(s.name)
    if (s.credentials.length === 0) return MSG_CREDENTIALS
  }
  return undefined
}

// Why stored `row` is invalid under `offer`, as `CheckTable` judges one row in Go; hosts are hostConflict's.
function storedRowError(offer: ServicesOffer | undefined, row: ServiceRowAnswer): string | undefined {
  const error = checkServiceRow(row)
  if (error || !offer) return error
  const seed = offer.seeds.find((s) => s.row.id === row.id)
  if (row.removed) return seed ? undefined : MSG_REMOVED_OWN
  if (!seed) return row.feature === offer.ownFeature ? undefined : MSG_OWN_FEATURE
  if (row.feature === offer.ownFeature) return MSG_SEED_ID
  return row.feature === seed.feature ? undefined : MSG_SEED_FEATURE
}

// The first row in effect whose public host is not allowed or already taken, with the stored row to blame: the row
// itself, or the edit holding the host of a seed that is not edited.
function hostConflict(offer: ServicesOffer, stored: readonly ServiceRowAnswer[]): { entry: EffectiveRow; message: string; blame?: ServiceRowAnswer } | undefined {
  const allowed = new Set(offer.hosts.map((h) => h.id))
  const taken = new Map<string, EffectiveRow>()
  for (const entry of effectiveRows(offer, stored)) {
    const h = entry.row.publicHost ?? ''
    const other = taken.get(h)
    if (!allowed.has(h) || other) {
      const blame = entry.index >= 0 ? entry : other
      return { entry, message: other ? MSG_HOST_TAKEN : MSG_PUBLIC_HOST, blame: blame && blame.index >= 0 ? stored[blame.index] : undefined }
    }
    taken.set(h, entry)
  }
  return undefined
}

/** Why `value` is no valid services table under `offer`, prefixed by the row's position; undefined when it is. */
export function checkServiceTable(offer: ServicesOffer | undefined, value: AnswerValue): string | undefined {
  if (!Array.isArray(value) || storedRows(value).length !== value.length) return MSG_TABLE
  const stored = storedRows(value)
  const ids = new Set<string>()
  for (const [i, row] of stored.entries()) {
    const error = ids.has(row.id) ? MSG_DUPLICATE_ID : storedRowError(offer, row)
    if (error) return `[${i + 1}] ${error}`
    ids.add(row.id)
  }
  const conflict = offer && hostConflict(offer, stored)
  if (!conflict) return undefined
  const { entry, message } = conflict
  return `${entry.index < 0 ? entry.row.id : `[${entry.index + 1}]`} ${message}`
}

/** The stored rows of `value` the server accepts, so one draft row does not take the whole table with it: invalid
 *  rows, a repeated id and rows on a refused public host are left out; removed seeds and valid rows stay. */
export function validServiceRows(offer: ServicesOffer | undefined, value: AnswerValue): ServiceRowAnswer[] {
  const ids = new Set<string>()
  let rows = storedRows(value).filter((r) => {
    const ok = !ids.has(r.id) && storedRowError(offer, r) === undefined
    if (ok) ids.add(r.id)
    return ok
  })
  if (!offer) return rows
  // Each pass leaves out one stored row; a conflict no stored row is to blame for is the bundle's, which Go refuses.
  for (let c = hostConflict(offer, rows); c?.blame; c = hostConflict(offer, rows)) rows = rows.filter((r) => r !== c?.blame)
  return rows
}

/** `rows` with the row at `index` replaced, or appended when `index` is -1. */
export function withRow(rows: readonly ServiceRowAnswer[], index: number, row: ServiceRowAnswer): ServiceRowAnswer[] {
  return index < 0 ? [...rows, row] : rows.map((r, i) => (i === index ? row : r))
}

/** A new credential of `type`; format, query and issuers take their defaults. */
export function credentialOf(type: string): ServiceCredential {
  return { type }
}
