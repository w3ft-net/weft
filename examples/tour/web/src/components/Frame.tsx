import { useEffect } from 'react'
import { refreshTour } from '../lib/tour'
import GraduationBanner from './GraduationBanner'
import WelcomeModal from './WelcomeModal'
import TourOverlay from './TourOverlay'

// What the tour puts above every signed-in page: the graduation banner, the
// welcome modal and the overlay that narrates each step.
export default function Frame() {
  useEffect(() => {
    void refreshTour()
  }, [])
  return (
    <>
      <GraduationBanner />
      <WelcomeModal />
      <TourOverlay />
    </>
  )
}
