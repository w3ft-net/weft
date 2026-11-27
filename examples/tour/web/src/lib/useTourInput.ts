import { useEffect } from 'react'
import type { ShellHandle } from '@weft/web'
import { useTourState } from './tour'

// Types the current lesson's suggested command into the shell's input whenever the
// lesson advances. The user only has to hit enter, and can still edit or clear it.
// It triggers on a step change rather than on every refresh so it doesn't fight
// edits made mid-lesson.
export function useTourInput(shell: ShellHandle): void {
  const tour = useTourState()
  const step = tour?.step
  const action = tour?.action
  const { ready, setInput, focus } = shell

  useEffect(() => {
    if (!ready) return
    if (!step || !step.startsWith('shell-') || !action) return
    setInput(action)
    focus()
  }, [ready, step, action, setInput, focus])

  // The overlay's re-paste button fires this event; the action is already in state.
  useEffect(() => {
    if (!ready) return
    const onPaste = () => {
      if (!action) return
      setInput(action)
      focus()
    }
    window.addEventListener('tour-action-paste', onPaste)
    return () => window.removeEventListener('tour-action-paste', onPaste)
  }, [ready, action, setInput, focus])
}
