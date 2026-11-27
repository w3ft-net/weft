import { useState } from 'react'
import { Link } from 'react-router-dom'
import { dismissGraduation, useTourState } from '../lib/tour'
import './GraduationBanner.css'

// GraduationBanner is the one-shot success banner shown right after the tour
// ends. The server says when it is pending; dismissing marks the notice seen so
// it does not return (the shell delivers the same notice, whichever comes first).
export default function GraduationBanner() {
  const tour = useTourState()
  const [dismissing, setDismissing] = useState(false)

  if (!tour?.pending_graduation) return null

  async function handleDismiss() {
    setDismissing(true)
    try {
      await dismissGraduation()
    } catch (e) {
      console.error('dismiss graduation notice:', e)
      setDismissing(false)
    }
  }

  return (
    <div className="graduation-banner" data-testid="graduation-banner">
      <div className="graduation-banner-body">
        <span className="graduation-banner-title">
          <span className="graduation-banner-sigil" aria-hidden="true">✓</span>
          you've graduated.
        </span>{' '}
        <span className="graduation-banner-copy">
          Time to connect logs of your own: create a namespace on the{' '}
          <Link to="/namespaces" data-testid="graduation-banner-namespaces-link">
            Namespaces
          </Link>{' '}
          page and point a source at it. Everything else is in the{' '}
          <Link to="/manual" data-testid="graduation-banner-manual-link">
            manual
          </Link>
          .
        </span>
      </div>
      <button
        type="button"
        className="graduation-banner-dismiss"
        onClick={handleDismiss}
        disabled={dismissing}
        data-testid="graduation-banner-dismiss-button"
        aria-label="Dismiss"
      >
        [x]
      </button>
    </div>
  )
}
