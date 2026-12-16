// The icons of the interface, drawn on a 16-unit grid in one stroke width. They inherit the text color.

const PATHS = {
  earlier: <path d="M10 3.5 5.5 8l4.5 4.5" />,
  later: <path d="M6 3.5 10.5 8 6 12.5" />,
  plus: <path d="M8 3.5v9M3.5 8h9" />,
  minus: <path d="M3.5 8h9" />,
  more: <><circle cx="3.5" cy="8" r="0.6" /><circle cx="8" cy="8" r="0.6" /><circle cx="12.5" cy="8" r="0.6" /></>,
  overview: <><rect x="2.5" y="2.5" width="4.5" height="4.5" rx="1" /><rect x="9" y="2.5" width="4.5" height="4.5" rx="1" /><rect x="2.5" y="9" width="4.5" height="4.5" rx="1" /><rect x="9" y="9" width="4.5" height="4.5" rx="1" /></>,
  compare: <path d="M2.5 12.5 6 8l2.5 2.5 5-6M2.5 6.5 5 4.5l3 1.5 5.5-2.5" />,
  paths: <><circle cx="3.5" cy="4" r="1.5" /><circle cx="3.5" cy="12" r="1.5" /><circle cx="12.5" cy="8" r="1.5" /><path d="M5 4.5c3 0 3.5 3 6 3.3M5 11.5c3 0 3.5-3 6-3.3" /></>,
  alarms: <path d="M4 11.5V7.5a4 4 0 0 1 8 0v4l1 1H3zM6.5 14h3" />,
  settings: <><path d="M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6" /><circle cx="10" cy="4.5" r="1.5" /><circle cx="6" cy="11.5" r="1.5" /></>,
  folder: <path d="M2.5 4.5v8h11v-6.5H8L6.5 4.5z" />,
  import: <path d="M8 2.5v7M5 6.5l3 3 3-3M3 11v2.5h10V11" />,
  menu: <path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" />,
  moon: <path d="M13 9.5A5.5 5.5 0 0 1 6.5 3a5.5 5.5 0 1 0 6.5 6.5z" />,
  sun: <><circle cx="8" cy="8" r="2.75" /><path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5M3.4 3.4l1 1M11.6 11.6l1 1M3.4 12.6l1-1M11.6 4.4l1-1" /></>,
  signout: <path d="M9.5 3.5h-6v9h6M7 8h6.5M11 5.5 13.5 8 11 10.5" />,
}

export type IconName = keyof typeof PATHS

export function Icon({ name }: { name: IconName }) {
  return (
    <svg class="icon-svg" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
      {PATHS[name]}
    </svg>
  )
}

/** The mark of the product: a median line with its smoke, on the accent color. */
export function BrandMark() {
  return (
    <svg class="brand-mark" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <rect width="20" height="20" rx="5" fill="var(--accent)" />
      <path d="M3 13.5c2.2 0 3-5.5 5.5-5.5S11 12 13.5 12 16 9 17 9" fill="none" stroke="var(--accent-ink)" stroke-opacity="0.35" stroke-width="4" stroke-linecap="round" />
      <path d="M3 13.5c2.2 0 3-5.5 5.5-5.5S11 12 13.5 12 16 9 17 9" fill="none" stroke="var(--accent-ink)" stroke-width="1.6" stroke-linecap="round" />
    </svg>
  )
}
