/** UI copy of the Stage 6 services table (ADR 0046), apart from the component so fast refresh keeps working. */

export const ID_COLUMN = 'Service id'
export const ADDRESS_COLUMN = 'In-cluster address'
export const PUBLIC_COLUMN = 'Public host and path'
export const SCOPES_COLUMN = 'Scopes and credential types'
export const STATE_COLUMN = 'State'

export const ADDRESS_HOST_LABEL = 'host'
export const ADDRESS_PORT_LABEL = 'port'
export const ADDRESS_PATH_LABEL = 'path prefix'
export const PUBLIC_HOST_LABEL = 'public host'
export const PUBLIC_PATH_LABEL = 'path'
export const SCOPE_NAME_LABEL = 'scope'
export const FORMAT_LABEL = 'format'
export const ISSUERS_LABEL = 'issuers'

export const SEEDED_BADGE = 'seeded'
export const EDITED_BADGE = 'edited'
export const OWN_BADGE = 'own'
export const KEPT_BADGE = 'kept from loaded file'
export const INCOMPLETE_BADGE = 'needs a credential type'
export const UNREADY_BADGE = 'waiting for answers it reads'
/** Why a kept row is read-only and how to hand it back to the table. */
export const KEPT_REASON =
  'The loaded file holds a hand-written version of this service’s route or registration, which stays as it is. To let the table manage it again, remove those elements from the file and load it again.'

export const RESET_ROW = 'Reset'
export const DELETE_ROW = 'Delete'
export const RESTORE_ROW = 'Restore'
export const ADD_SCOPE = 'Add scope'
export const REMOVE_SCOPE = 'Remove scope'
export const ADD_OWN_SERVICE = 'Add own service'
export const NO_FREE_HOST = 'Own services need a free public host; more hosts come with the Advanced section.'
export const OWN_OFF_HINT = 'Own services need the feature'
export const NO_TYPES_TEXT = 'The data space defines no credential types yet, so there are none to require.'
export const DEFINE_TYPES_LINK = 'Define them on Stage 3'
export const UNDEFINED_TYPE = 'not defined by the data space'
export const REMOVED_HEADING = 'Deleted seeded services'
export const DELETE_TITLE = 'Delete a seeded service?'
export const DELETE_TEXT =
  'Its routes and verifier registration are no longer written, and turning its feature on again does not bring it back. Restore it from the list of deleted services.'
export const KEEP_ROW = 'Keep'
export const NOT_RESOLVED = 'unresolved'
/** The table's intro, including the user-visible consequence of decision 7 of ADR 0046. */
export const TABLE_HINT =
  'Each row writes both the service’s APISIX routes and its verifier registration, so the two cannot disagree. An enabled seeded service needs a credential type the data space defines before the configuration can be generated.'
/** On the own-services page: where its services are added. */
export const OWN_POINTER = 'Own services are added in the table on the page'

/** The badge of a row whose feature `title` is off. */
export function offBadge(title: string): string {
  return `off: enable ${title}`
}

/** The accessible name of the input `part` of the row at `row` (1-based). */
export function cellLabel(part: string, row: number): string {
  return `${part} of service ${row}`
}

/** The accessible name of the credential type checkbox `type` in scope `scope` of row `row`. */
export function typeLabel(type: string, scope: number, row: number): string {
  return `${type} in scope ${scope} of service ${row}`
}
