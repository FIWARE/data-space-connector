/** UI copy of Stage 5's exclusion note (ADR 0030); the core returns the excluding dependency id only. */

// Why a Stage 4 dependency's chosen mode turned a feature off, keyed by dependency id (ADR 0030).
const EXCLUDED_BY: Record<string, string> = { keycloak: 'Provided by the existing Keycloak' }

/** The note under a feature that `dependency`'s Stage 4 mode excludes; the link to Stage 4 follows it. */
export function excludedText(dependency: string): string {
  return EXCLUDED_BY[dependency] ?? 'Turned off by a choice'
}
