import { render } from 'preact'
import { App, ErrorBoundary } from './App'
import './ui/theme.css'
import './styles.css'

render(<ErrorBoundary><App /></ErrorBoundary>, document.getElementById('app') as HTMLElement)
