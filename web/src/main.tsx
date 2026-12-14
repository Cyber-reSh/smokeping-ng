import { render } from 'preact'
import { App, ErrorBoundary } from './App'
import './styles.css'

render(<ErrorBoundary><App /></ErrorBoundary>, document.getElementById('app') as HTMLElement)
