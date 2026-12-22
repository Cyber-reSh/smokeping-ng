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
  // Filled, so a folder differs from a host at the size of a list row.
  'folder-fill': <path d="M1.5 3v10.5h13V5H8L6.5 3z" fill="currentColor" fill-opacity="0.3" />,
  'folder-plus': <path d="M13.5 8V6H8L6.5 4.5h-4v8H8M12 10v4M10 12h4" />,
  import: <path d="M8 2.5v7M5 6.5l3 3 3-3M3 11v2.5h10V11" />,
  menu: <path d="M2.5 4.5h11M2.5 8h11M2.5 11.5h11" />,
  moon: <path d="M13 9.5A5.5 5.5 0 0 1 6.5 3a5.5 5.5 0 1 0 6.5 6.5z" />,
  sun: <><circle cx="8" cy="8" r="2.75" /><path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5M3.4 3.4l1 1M11.6 11.6l1 1M3.4 12.6l1-1M11.6 4.4l1-1" /></>,
  signout: <path d="M9.5 3.5h-6v9h6M7 8h6.5M11 5.5 13.5 8 11 10.5" />,
  search: <><circle cx="7" cy="7" r="4.5" /><path d="m13.5 13.5-3.2-3.2" /></>,
  close: <path d="M4 4l8 8M12 4l-8 8" />,
  check: <path d="M3.5 8.5 6.5 11.5 12.5 4.5" />,
  copy: <><rect x="5.5" y="5.5" width="8" height="8" rx="1.5" /><path d="M10.5 5.5v-2a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2" /></>,
  down: <path d="M4 6l4 4 4-4" />,
  right: <path d="M6 4l4 4-4 4" />,
  link: <path d="M7 9a3 3 0 0 0 4.2.2l2-2a3 3 0 0 0-4.2-4.2l-.8.8M9 7a3 3 0 0 0-4.2-.2l-2 2a3 3 0 0 0 4.2 4.2l.8-.8" />,
  download: <path d="M8 2.5v7.5M4.5 7 8 10.5 11.5 7M3 13.5h10" />,
  calendar: <><rect x="2.5" y="3.5" width="11" height="10" rx="1.5" /><path d="M2.5 6.5h11M5.5 2v3M10.5 2v3" /></>,
  trash: <path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.5 9h6l.5-9M7 7v4M9 7v4" />,
  edit: <path d="M10.5 3 13 5.5 6 12.5H3.5V10z" />,
  monitor: <><rect x="2" y="3" width="12" height="8" rx="1.5" /><path d="M6 14h4M8 11v3" /></>,
  keyboard: <><rect x="1.5" y="4" width="13" height="8" rx="1.5" /><path d="M4 7h.01M6.5 7h.01M9 7h.01M11.5 7h.01M5 9.5h6" /></>,
  info: <><circle cx="8" cy="8" r="6" /><path d="M8 7.5v3.5M8 5h.01" /></>,
  eye: <><path d="M1.5 8s2.4-4.5 6.5-4.5S14.5 8 14.5 8s-2.4 4.5-6.5 4.5S1.5 8 1.5 8Z" /><circle cx="8" cy="8" r="2" /></>,
  'eye-off': <><path d="M6.6 3.7A6.4 6.4 0 0 1 8 3.5C12.1 3.5 14.5 8 14.5 8a11 11 0 0 1-1.7 2.2M4.1 4.9C2.4 6.1 1.5 8 1.5 8s2.4 4.5 6.5 4.5c1.1 0 2.1-.3 2.9-.8" /><path d="M2 2l12 12" /></>,
  lock: <><rect x="3" y="7" width="10" height="7" rx="1.5" /><path d="M5.5 7V5a2.5 2.5 0 0 1 5 0v2M8 10v1.5" /></>,
  alert: <><path d="M8 2 14.5 13.5h-13z" /><path d="M8 6.5v3M8 11.5h.01" /></>,
  clock: <><circle cx="8" cy="8" r="5.75" /><path d="M8 4.75V8l2.25 1.5" /></>,
}

export type IconName = keyof typeof PATHS

export function Icon({ name, class: cls }: { name: IconName; class?: string }) {
  return (
    <svg class={cls ? `icon-svg ${cls}` : 'icon-svg'} viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
      {PATHS[name]}
    </svg>
  )
}

/** The mark of the product: a median line with its smoke, on the accent color. */
export function BrandMark() {
  return (
    <svg class="block size-5 shrink-0" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <rect width="20" height="20" rx="5" fill="var(--brand, var(--accent))" />
      <path d="M3 13.5c2.2 0 3-5.5 5.5-5.5S11 12 13.5 12 16 9 17 9" fill="none" stroke="#ffffff" stroke-opacity="0.35" stroke-width="4" stroke-linecap="round" />
      <path d="M3 13.5c2.2 0 3-5.5 5.5-5.5S11 12 13.5 12 16 9 17 9" fill="none" stroke="#ffffff" stroke-width="1.6" stroke-linecap="round" />
    </svg>
  )
}
