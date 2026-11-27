import type { Extension } from '@weft/web'
import Frame from './components/Frame'
import { useTourInput } from './lib/useTourInput'

// The open app plus the guided tour: an overlay above every page and a suggested
// command typed into the shell. Everything else is core's.
const extension: Extension = {
  frame: Frame,
  useShell: useTourInput,
}

export default extension
