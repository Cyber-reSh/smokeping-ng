// The few icons of the interface, drawn in one stroke width. They inherit the text color.

const PATHS: Record<string, preact.JSX.Element> = {
  earlier: <path d="M10 3.5 5.5 8l4.5 4.5" />,
  later: <path d="M6 3.5 10.5 8 6 12.5" />,
  plus: <path d="M8 3.5v9M3.5 8h9" />,
  minus: <path d="M3.5 8h9" />,
  more: <><circle cx="3.5" cy="8" r="0.6" /><circle cx="8" cy="8" r="0.6" /><circle cx="12.5" cy="8" r="0.6" /></>,
}

export type IconName = 'earlier' | 'later' | 'plus' | 'minus' | 'more'

export function Icon({ name }: { name: IconName }) {
  return (
    <svg class="icon-svg" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false"
      fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">
      {PATHS[name]}
    </svg>
  )
}
