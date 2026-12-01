import { act, fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Reason, type Prerequisite } from '../api/prerequisites'
import { repositoryDocUrl } from '../links'
import { installCommands, INSTALL_SPECS } from '../test/api'
import { PREREQUISITE_COPY, PREREQUISITE_DOC_LINK, PREREQUISITE_NEVER_RUNS, PREREQUISITE_RUN, prerequisiteHeading, prerequisiteReasonText } from './infrastructureText'
import { PrerequisitePanel } from './PrerequisitePanel'

const POSTGRES_SPEC = INSTALL_SPECS.postgres
const POSTGRES: Prerequisite = {
  dependency: 'postgres',
  title: 'PostgreSQL',
  reason: Reason.NotScanned,
  probe: 'postgresOperator',
  install: POSTGRES_SPEC,
  commands: installCommands(POSTGRES_SPEC, 'dsc'),
}

const panel = () => screen.getByRole('region', { name: prerequisiteHeading(POSTGRES.title) })

describe('PrerequisitePanel', () => {
  it('shows the upstream chart, the pinned version, the commands, the why line and the fixed note', () => {
    render(<PrerequisitePanel prerequisite={POSTGRES} />)
    expect(screen.getByRole('link', { name: 'postgres-operator-charts/postgres-operator' })).toHaveAttribute('href', POSTGRES_SPEC.repoURL)
    expect(panel()).toHaveTextContent('version 1.15.1')
    expect(panel().querySelector('pre code')?.textContent).toBe(POSTGRES.commands.join('\n'))
    expect(screen.getByText(POSTGRES_SPEC.why, { exact: false })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: PREREQUISITE_DOC_LINK })).toHaveAttribute('href', repositoryDocUrl(POSTGRES_SPEC.doc))
    expect(screen.getByRole('note')).toHaveTextContent(PREREQUISITE_NEVER_RUNS)
  })

  it('copies both lines joined by a newline', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    render(<PrerequisitePanel prerequisite={POSTGRES} />)
    await act(async () => void fireEvent.click(screen.getByRole('button', { name: PREREQUISITE_COPY })))
    expect(writeText).toHaveBeenCalledWith(`${POSTGRES.commands[0]}\n${POSTGRES.commands[1]}`)
  })

  it('renders no run button without onRun', () => {
    render(<PrerequisitePanel prerequisite={POSTGRES} />)
    expect(screen.queryByRole('button', { name: PREREQUISITE_RUN })).toBeNull()
  })

  it('hands the prerequisite to onRun once one is given', () => {
    const onRun = vi.fn()
    render(<PrerequisitePanel prerequisite={POSTGRES} onRun={onRun} />)
    fireEvent.click(screen.getByRole('button', { name: PREREQUISITE_RUN }))
    expect(onRun).toHaveBeenCalledWith(POSTGRES)
  })

  it.each(Object.values(Reason))('shows its own reason line for %s', (reason) => {
    render(<PrerequisitePanel prerequisite={{ ...POSTGRES, reason }} />)
    const others = Object.values(Reason).filter((r) => r !== reason)
    expect(panel()).toHaveTextContent(prerequisiteReasonText(reason))
    expect(others.map(prerequisiteReasonText)).not.toContain(prerequisiteReasonText(reason))
  })
})
