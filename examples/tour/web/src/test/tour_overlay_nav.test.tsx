// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'

const advanceTour = vi.fn()
const authStep = vi.hoisted(() => ({ current: 'dashboards' }))
vi.mock('../lib/tour', () => ({
  advanceTour: (s: string) => advanceTour(s),
  // 'dashboards' is the last panel step: "drop into the shell"
  useTourState: () => ({ step: authStep.current, dismissed: false, pending_graduation: false }),
}))

import TourOverlay from '../components/TourOverlay'

// Where the router is, as text, so a test can see where the overlay sent it.
function Here() {
  return <div data-testid="here">{useLocation().pathname}</div>
}

describe('TourOverlay: last panel step hands off to the shell', () => {
  const loc = { reload: vi.fn(), assign: vi.fn(), pathname: '/dashboards' }

  beforeEach(() => {
    advanceTour.mockResolvedValue(undefined)
    vi.stubGlobal('location', loc)
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('navigates to /shell after advancing, without reloading the page', async () => {
    render(
      <MemoryRouter initialEntries={['/dashboards']}>
        <TourOverlay />
        <Here />
      </MemoryRouter>,
    )
    fireEvent.click(screen.getByTestId('tour-overlay-shell-button'))
    await waitFor(() => expect(advanceTour).toHaveBeenCalledWith('dashboards'))
    await waitFor(() => expect(screen.getByTestId('here').textContent).toBe('/shell'))
    // The page stays loaded: in a stack that lives in the page, a reload restarts it.
    expect(loc.assign).not.toHaveBeenCalled()
    expect(loc.reload).not.toHaveBeenCalled()
  })
})

describe('TourOverlay: panel steps and the final step', () => {
  const loc = { reload: vi.fn(), assign: vi.fn(), pathname: '/' }

  beforeEach(() => {
    advanceTour.mockResolvedValue(undefined)
    vi.stubGlobal('location', loc)
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  it('off its page, a panel step offers to go there instead of describing it', () => {
    authStep.current = 'namespaces'
    render(<MemoryRouter initialEntries={['/shell']}><TourOverlay /></MemoryRouter>)
    expect(screen.getByTestId('tour-overlay-copy').textContent).toContain('to get started')
    expect(screen.getByTestId('tour-overlay-start-button')).toBeTruthy()
    expect(document.body.dataset.tourHighlight).toBeUndefined()
  })

  it('on its page, next advances and lands on the following page', async () => {
    authStep.current = 'namespaces'
    render(<MemoryRouter initialEntries={['/namespaces']}><TourOverlay /><Here /></MemoryRouter>)
    expect(screen.getByTestId('tour-overlay-copy').textContent).toContain('Namespaces are containers')
    fireEvent.click(screen.getByTestId('tour-overlay-next-button'))
    await waitFor(() => expect(advanceTour).toHaveBeenCalledWith('namespaces'))
    await waitFor(() => expect(screen.getByTestId('here').textContent).toBe('/dashboards'))
    expect(loc.assign).not.toHaveBeenCalled()
  })

  it('a panel page that redirects into its subtree still counts as on the page', () => {
    authStep.current = 'dashboards'
    render(<MemoryRouter initialEntries={['/dashboards/loom-overview']}><TourOverlay /></MemoryRouter>)
    expect(screen.getByTestId('tour-overlay-shell-button')).toBeTruthy()
    expect(screen.queryByTestId('tour-overlay-start-button')).toBeNull()
  })

  it('the graduate step offers to finish the tour', async () => {
    authStep.current = 'graduate'
    render(<MemoryRouter initialEntries={['/shell']}><TourOverlay /></MemoryRouter>)
    expect(document.body.dataset.tourHighlight).toBeUndefined()
    fireEvent.click(screen.getByTestId('tour-overlay-finish-button'))
    await waitFor(() => expect(advanceTour).toHaveBeenCalledWith('graduate'))
  })
})
