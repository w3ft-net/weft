import { useNavigate } from 'react-router-dom'
import { Pane } from '@weft/web'
import { advanceTour, dismissTour, useTourState } from '../lib/tour'
import './WelcomeModal.css'

// WelcomeModal greets a user who has not started the tour. "Start the tour"
// advances to the first page and goes there; "skip" dismisses it for good.
export default function WelcomeModal() {
  const tour = useTourState()
  const navigate = useNavigate()

  if (!tour || tour.step !== 'welcome' || tour.dismissed) return null

  async function handleStart() {
    try {
      await advanceTour('welcome')
    } catch (e) {
      console.error('advance welcome:', e)
      return
    }
    navigate('/namespaces') // the tour's first page; its overlay takes over
  }

  async function handleSkip() {
    try {
      await dismissTour()
    } catch (e) {
      console.error('dismiss tour:', e)
    }
  }

  return (
    <div className="welcome-modal-backdrop" data-testid="welcome-modal-backdrop">
      <Pane
        className="welcome-modal"
        title="welcome to weft"
        role="dialog"
        aria-modal="true"
        aria-label="welcome to weft"
        data-testid="welcome-modal"
      >
        <p className="welcome-modal-body">
          This stack comes with <strong>Loom Inc</strong>, a made-up company with realistic logs
          flowing through it. Take the tour and we'll walk you through every part of weft using
          Loom's data.
        </p>
        <p className="welcome-modal-body welcome-modal-body-quiet">
          You can leave the tour at any time and connect logs of your own.
        </p>
        <div className="welcome-modal-actions">
          <button className="tui-btn" onClick={handleSkip} data-testid="welcome-modal-skip-button">
            skip
          </button>
          <button
            className="tui-btn tui-btn-primary"
            onClick={handleStart}
            data-testid="welcome-modal-start-button"
            autoFocus
          >
            start the tour
          </button>
        </div>
      </Pane>
    </div>
  )
}
