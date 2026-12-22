// Runs before every test file.
import { configure } from '@testing-library/preact'

/**
 * How long findBy… and waitFor wait for the page, in milliseconds. The default of one second is too short on a busy
 * machine, where a whole page with its requests takes longer to draw; a test that passes returns as soon as the
 * element is there, so the longer limit costs nothing.
 */
const WAIT_FOR_PAGE_MS = 5000

configure({ asyncUtilTimeout: WAIT_FOR_PAGE_MS })
