// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'

const apiFetch = vi.hoisted(() => vi.fn())
vi.mock('@weft/web', async () => ({
  apiFetch,
  Pane: ({ children, ...rest }: { children: React.ReactNode }) => <div {...rest}>{children}</div>,
}))

import { advanceTour, refreshTour, useTourState } from '../lib/tour'
import WelcomeModal from '../components/WelcomeModal'
import GraduationBanner from '../components/GraduationBanner'

function State() {
  return <div data-testid="state">{useTourState()?.step ?? 'none'}</div>
}

describe('the tour state', () => {
  afterEach(() => {
    cleanup()
    vi.clearAllMocks()
  })

  it('is read from the server and re-read after an advance', async () => {
    apiFetch.mockImplementation(async (path: string) =>
      path === '/api/tour' ? { step: apiFetch.mock.calls.length > 2 ? 'namespaces' : 'welcome', dismissed: false, pending_graduation: false } : undefined)
    render(<State />)
    expect(screen.getByTestId('state').textContent).toBe('none')
    await refreshTour()
    await waitFor(() => expect(screen.getByTestId('state').textContent).toBe('welcome'))
    await advanceTour('welcome')
    expect(apiFetch).toHaveBeenCalledWith('/api/tour/advance', expect.objectContaining({ method: 'POST' }))
    await waitFor(() => expect(screen.getByTestId('state').textContent).toBe('namespaces'))
  })

  it('a failed read keeps the last state', async () => {
    apiFetch.mockResolvedValueOnce({ step: 'welcome', dismissed: false, pending_graduation: false })
    await refreshTour()
    apiFetch.mockRejectedValueOnce(new Error('down'))
    vi.spyOn(console, 'error').mockImplementation(() => {})
    await refreshTour()
    render(<State />)
    expect(screen.getByTestId('state').textContent).toBe('welcome')
  })

  it('the welcome modal starts the tour and goes to its first page', async () => {
    apiFetch.mockResolvedValue({ step: 'welcome', dismissed: false, pending_graduation: false })
    await refreshTour()
    render(<MemoryRouter><WelcomeModal /></MemoryRouter>)
    fireEvent.click(screen.getByTestId('welcome-modal-start-button'))
    await waitFor(() => expect(apiFetch).toHaveBeenCalledWith('/api/tour/advance', expect.objectContaining({ body: JSON.stringify({ step: 'welcome' }) })))
  })

  it('the graduation banner shows only while a notice is pending', async () => {
    apiFetch.mockResolvedValue({ step: 'done', dismissed: false, pending_graduation: false })
    await refreshTour()
    const { rerender } = render(<MemoryRouter><GraduationBanner /></MemoryRouter>)
    expect(screen.queryByTestId('graduation-banner')).toBeNull()
    apiFetch.mockResolvedValue({ step: 'done', dismissed: false, pending_graduation: true })
    await refreshTour()
    rerender(<MemoryRouter><GraduationBanner /></MemoryRouter>)
    await waitFor(() => expect(screen.getByTestId('graduation-banner')).toBeTruthy())
  })
})
