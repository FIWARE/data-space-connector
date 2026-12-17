/** The Expert editor's marks as plain data: owned lines and line diagnostics, free of CodeMirror so jsdom can test them. */
import type { OwnedLine } from '../api/expert'
import type { Finding, Severity } from '../api/render'

/** A diagnostic on a 1-based line of the editor's text. */
export interface LineMark {
  line: number
  severity: Severity
  message: string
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
