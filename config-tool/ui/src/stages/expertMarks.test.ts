// The Expert editor's marks and line separators as plain data, free of CodeMirror layout.
import { describe, expect, it } from 'vitest'
import type { Finding } from '../api/render'
import { StageId } from '../state/stageIds'
import { findingMessage, focusedLine, lineMarks, ownedLines } from './expertMarks'
import { lineSeparator, nothingChanged, validateSummary } from './expertText'

const LINES = 5

function finding(line: number | undefined, message = `at ${line}`): Finding {
  return { rule: 'schema', severity: 'error', layer: 'schema', stage: StageId.Review, field: 'overrides.a', message, consequence: '', doc: '', line }
}

describe('ownedLines', () => {
  it('dedups, sorts and drops lines outside the text', () => {
    const owned = [3, 1, 3, 0, LINES + 1, LINES].map((line) => ({ path: `p${line}`, line }))
    expect(ownedLines(owned, LINES)).toEqual([1, 3, LINES])
  })
})

describe('lineMarks', () => {
  it('places findings with a line of the text and keeps the rest unplaced', () => {
    const inside = finding(2)
    const { marks, unplaced } = lineMarks([inside, finding(undefined, 'no line'), finding(LINES + 1)], LINES)
    expect(marks).toEqual([{ line: 2, severity: 'error', message: inside.message }])
    expect(unplaced.map((f) => f.message)).toEqual(['no line', `at ${LINES + 1}`])
  })
})

describe('findingMessage', () => {
  it.each<[string, string, string | undefined, string]>([
    ['a schema field', 'overrides.keycloak.replicas', undefined, 'keycloak.replicas: m'],
    ['a field without the prefix', 'answers.domain.base', undefined, 'answers.domain.base: m'],
    ['an attributed finding, by its values path', 'answers.domain.base', 'keycloak.ingress.hostname', 'keycloak.ingress.hostname: m'],
  ])('prefixes the message with the key of %s', (_, field, path, want) => {
    expect(findingMessage({ field, message: 'm', path })).toBe(want)
  })
})

describe('focusedLine', () => {
  const owned = [{ path: 'tracing.enabled', line: 2 }]
  const findings = [{ path: 'keycloak.replicas', pathLine: 4 }]
  it.each<[string, { path: string; line?: number }, number | undefined]>([
    ['the given line', { path: 'tracing.enabled', line: 3 }, 3],
    ['an owned key', { path: 'tracing.enabled' }, 2],
    ['a finding key', { path: 'keycloak.replicas' }, 4],
    ['an unknown key', { path: 'nowhere' }, undefined],
  ])('places %s', (_, focus, want) => {
    expect(focusedLine(focus, owned, findings)).toBe(want)
  })
})

describe('lineSeparator', () => {
  it.each([
    ['LF', 'a: 1\nb: 2\n', '\n'],
    ['CRLF', 'a: 1\r\nb: 2\r\n', '\r\n'],
    ['CR', 'a: 1\rb: 2\r', '\r'],
    ['BOM and CRLF', '﻿a: 1\r\n', '\r\n'],
    ['no line break', 'a: 1', '\n'],
  ])('detects %s', (_, text, want) => {
    expect(lineSeparator(text)).toBe(want)
  })
})

describe('nothingChanged', () => {
  it.each([
    [{ hand: [], removed: [], rerendered: [] }, true],
    [{ hand: ['a'], removed: [], rerendered: [] }, false],
    [{ hand: [], removed: ['a'], rerendered: [] }, false],
    [{ hand: [], removed: [], rerendered: ['a'] }, false],
  ])('%j is %s', (report, want) => {
    expect(nothingChanged(report)).toBe(want)
  })
})

describe('validateSummary', () => {
  it.each([
    [0, 0, 'Valid against chart 1.0.'],
    [2, 0, '2 schema errors against chart 1.0; see the marked lines.'],
    [1, 1, '1 schema error against chart 1.0; see the list below.'],
    [2, 1, '2 schema errors against chart 1.0; see the marked lines and the list below.'],
  ])('%i errors, %i unplaced', (errors, unplaced, want) => {
    expect(validateSummary('1.0', errors, unplaced)).toBe(want)
  })
})
