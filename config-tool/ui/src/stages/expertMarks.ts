/** The Expert editor's marks as plain data: owned lines and line diagnostics, free of CodeMirror so jsdom can test them. */
import type { OwnedLine } from '../api/expert'
import type { Finding, Severity } from '../api/render'

/** A diagnostic on a 1-based line of the editor's text. */
export interface LineMark {
  line: number
  severity: Severity
  message: string
}

/** The field prefix of a schema finding (Go `overrides.FieldPrefix`); the rest of the field is the key's path. */
export const SCHEMA_FIELD_PREFIX = 'overrides.'

/** A finding's message prefixed with its key, for a list where no editor line shows which key it concerns. */
export function keyedMessage(path: string, message: string): string {
  return `${path}: ${message}`
}

/** The key path of a schema finding's field; undefined for any other finding. */
export function schemaPath(field: string): string | undefined {
  return field.startsWith(SCHEMA_FIELD_PREFIX) ? field.slice(SCHEMA_FIELD_PREFIX.length) : undefined
}

/** keyedMessage by the finding's values path; an attributed finding's field names an answer, not the key. */
export function findingMessage(f: Pick<Finding, 'field' | 'message' | 'path'>): string {
  return keyedMessage(f.path || (schemaPath(f.field) ?? f.field), f.message)
}

/** The line the editor should focus for a key: the given line, else the key's owned or finding line; undefined if none. */
export function focusedLine(
  focus: { path: string; line?: number },
  owned: readonly OwnedLine[],
  findings: readonly Pick<Finding, 'path' | 'pathLine'>[],
): number | undefined {
  return focus.line || owned.find((o) => o.path === focus.path)?.line || findings.find((f) => f.path === focus.path)?.pathLine || undefined
}

/** The distinct, sorted 1-based lines of owned that lie in a text of lineCount lines. */
export function ownedLines(owned: readonly OwnedLine[], lineCount: number): number[] {
  return [...new Set(owned.map((o) => o.line))].filter((line) => line >= 1 && line <= lineCount).sort((a, b) => a - b)
}

/** The findings that name a line of a text of lineCount lines, as diagnostics; the rest stay unplaced. */
export function lineMarks<T extends Pick<Finding, 'line' | 'severity' | 'message'>>(
  findings: readonly T[],
  lineCount: number,
): { marks: LineMark[]; unplaced: T[] } {
  const marks: LineMark[] = []
  const unplaced: T[] = []
  for (const f of findings) {
    if (f.line !== undefined && f.line >= 1 && f.line <= lineCount) {
      marks.push({ line: f.line, severity: f.severity, message: f.message })
    } else {
      unplaced.push(f)
    }
  }
  return { marks, unplaced }
}
