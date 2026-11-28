import { useEffect, Fragment, type ReactNode } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { advanceTour, useTourState } from '../lib/tour'
import './TourOverlay.css'

// renderPromptCopy turns a lesson Prompt string into React nodes, with
// `backtick`-wrapped spans becoming <code> and \n\n splitting into
// paragraphs. Lesson copy in tour/lessons.go only
// uses those two features — keeping this inline avoids pulling in a
// full markdown dep just for the overlay.
function renderPromptCopy(text: string): ReactNode {
  const paragraphs = text.split(/\n\n+/)
  return paragraphs.map((p, pi) => (
    <p key={pi} className="tour-overlay-copy-paragraph">
      {renderInlineBackticks(p)}
    </p>
  ))
}

function renderInlineBackticks(text: string): ReactNode[] {
  const parts = text.split(/(`[^`]+`)/g)
  return parts.map((part, i) => {
    if (part.startsWith('`') && part.endsWith('`') && part.length >= 2) {
      return <code key={i}>{part.slice(1, -1)}</code>
    }
    return <Fragment key={i}>{part}</Fragment>
  })
}

// PanelStep describes one step of the panel-tour stage. The copy
// describes the page at `route`, so the overlay only shows it once the
// user is on that page; elsewhere it offers a button that goes there.
// Next advances the step and lands on the following page.
//
// The shell-* steps live in a separate map below — their copy comes
// from the server (onboarding_prompt), so the frontend only needs the
// step → highlight-target mapping.
interface PanelStep {
  step: string
  route: string
  label: string          // what the page is called, for "show me the …"
  copy: string
}

// GRADUATE_STEP follows the last shell lesson. Finishing the lesson
// must not eject the user mid-shell, so the tour parks here until they
// click out of it.
const GRADUATE_STEP = 'graduate'
const GRADUATE_COPY =
  "That's a wrap! Feel free to poke around Loom's logs and setup before you blaze your own trail. When you're ready, finish the tour and connect a log source of your own."

const PANEL_STEPS: PanelStep[] = [
  {
    step: 'namespaces',
    route: '/namespaces',
    label: 'namespaces',
    copy:
      "Namespaces are containers for log integrations. You can organize your log producers however you want, but we tend to think of namespaces as an application, and then the environments and services in that application get assigned tokens within that namespace. You can create namespaces here in the browser or using the weft CLI. This demo has only one namespace (loom, a made-up company's logs), but you can have as many as you like.",
  },
  {
    step: 'dashboards',
    route: '/dashboards',
    label: 'dashboards',
    copy:
      "Dashboards can be viewed here in the browser or in the terminal. Dashboards are defined in YAML and are built on top of timeseries data you create with crons operating on your logs or metrics data from weftd — all of which happens in the weft shell. This demo has only one dashboard so we drop right into it, but when you have multiple, you see a list of them.",
  },
]

// shell-* step → which shell-chrome button to highlight (if any).
// Steps not in this map render the floating overlay only, no
// highlighted button. Hardcoded on the client because the testids
// are UI-element names that already live here.
const SHELL_HIGHLIGHT_TARGETS: Record<string, string> = {
  'shell-cron':           'shell-watches-toggle-button',
  'shell-bin-bash':       'shell-functions-toggle-button',
  'shell-bin-lua':        'shell-functions-toggle-button',
  'shell-notify':         'shell-etc-toggle-button',  // /etc/notify.yaml
  'shell-usage':          'shell-etc-toggle-button',  // /etc/usage
  'shell-dashboard-yaml': 'shell-etc-toggle-button',  // /etc/dashboards/*.yaml
  'shell-tmp':            'shell-tmp-toggle-button',
}

export default function TourOverlay() {
  const tour = useTourState()
  const location = useLocation()
  const navigate = useNavigate()

  const step = tour?.step
  const dismissed = tour?.dismissed
  const isShell = !!step && step.startsWith('shell-')
  const panel = step ? PANEL_STEPS.find(s => s.step === step) : null
  const isGraduate = step === GRADUATE_STEP

  // Update body[data-tour-highlight] every render so CSS can pulse
  // the right element. Cleanup runs in a separate effect so we
  // don't strand a stale value on unmount.
  useEffect(() => {
    if (!step || dismissed) {
      delete document.body.dataset.tourHighlight
      return
    }
    if (isShell && SHELL_HIGHLIGHT_TARGETS[step]) {
      document.body.dataset.tourHighlight = SHELL_HIGHLIGHT_TARGETS[step]
    } else {
      delete document.body.dataset.tourHighlight
    }
  }, [step, dismissed, isShell])

  if (!step || dismissed) return null
  if (!panel && !isShell && !isGraduate) return null

  // Build the current copy + actions.
  let copy: string
  let progress: string
  let primaryAction: { label: string; testId: string; onClick: () => void } | null = null

  if (panel) {
    const idx = PANEL_STEPS.findIndex(s => s.step === step)
    progress = `tour ${idx + 1}/${PANEL_STEPS.length}`
    // /dashboards redirects to /dashboards/<name>, so match the subtree.
    const onPage = location.pathname === panel.route || location.pathname.startsWith(panel.route + '/')
    if (!onPage) {
      copy = `Click “show me ${panel.label}” to get started.`
      primaryAction = {
        label: `show me ${panel.label}`,
        testId: 'tour-overlay-start-button',
        onClick: () => navigate(panel.route),
      }
    } else {
      copy = panel.copy
      const isLastPanel = idx === PANEL_STEPS.length - 1
      primaryAction = {
        label: isLastPanel ? 'drop into the shell' : 'next',
        testId: isLastPanel ? 'tour-overlay-shell-button' : 'tour-overlay-next-button',
        onClick: () => {
          advanceTour(step)
            .then(() => {
              // Each step lands on the next page the tour describes; the
              // last hands off to the shell. advanceTour has already read the
              // new step into the tour's store, so the app need not reload: a
              // reload restarts a stack that lives in the page.
              navigate(isLastPanel ? '/shell' : PANEL_STEPS[idx + 1].route)
            })
            .catch(e => console.error('panel-tour next:', e))
        },
      }
    }
  } else if (isGraduate) {
    copy = GRADUATE_COPY
    progress = 'tour: done'
    primaryAction = {
      label: 'finish the tour',
      testId: 'tour-overlay-finish-button',
      onClick: () => {
        advanceTour(GRADUATE_STEP).catch(e => console.error('finish tour:', e))
      },
    }
  } else {
    // Shell phase. Copy comes from the server; the user advances by
    // running the lesson's Action verbatim (we pre-inject it into the
    // input).
    copy = tour?.prompt || `Lesson ${step}…`
    progress = 'tour: shell'
    // Following the sidebar highlights ends on a panel page with a shell
    // card but no shell; give the user the way in.
    if (location.pathname !== '/shell') {
      primaryAction = {
        label: 'drop into the shell',
        testId: 'tour-overlay-shell-button',
        onClick: () => navigate('/shell'),
      }
    }
  }

  const shellAction = isShell ? tour?.action : undefined

  return (
    <div className="tour-overlay" role="dialog" aria-label={progress} data-testid="tour-overlay">
      <div className="tour-overlay-progress" data-testid="tour-overlay-progress">
        {progress}
      </div>
      <div className="tour-overlay-copy" data-testid="tour-overlay-copy">
        {renderPromptCopy(copy)}
      </div>
      {shellAction && (
        <button
          type="button"
          className="tour-overlay-paste"
          title={`Re-paste: ${shellAction}`}
          aria-label="Re-paste suggested command"
          data-testid="tour-overlay-paste-button"
          onClick={() => {
            window.dispatchEvent(new CustomEvent('tour-action-paste'))
          }}
        >
          <span className="tour-overlay-paste-prompt" aria-hidden="true">$</span>
          <code className="tour-overlay-paste-text">{shellAction}</code>
          <span className="tour-overlay-paste-hint" aria-hidden="true">paste</span>
        </button>
      )}
      {primaryAction && (
        <div className="tour-overlay-actions">
          <button
            className="tour-overlay-button tui-btn tui-btn-primary"
            onClick={primaryAction.onClick}
            data-testid={primaryAction.testId}
          >
            {primaryAction.label}
          </button>
        </div>
      )}
    </div>
  )
}
