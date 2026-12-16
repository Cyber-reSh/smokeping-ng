import type { ButtonHTMLAttributes } from 'preact'

/** Joins class names and skips empty parts. */
export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ')
}

export type Variant = 'default' | 'outline' | 'ghost' | 'secondary' | 'destructive'
export type Size = 'sm' | 'md' | 'icon' | 'icon-sm'

const VARIANTS: Record<Variant, string> = {
  default: 'bg-primary text-primary-foreground shadow-xs hover:opacity-90',
  outline: 'border border-input bg-card shadow-xs hover:bg-hover',
  ghost: 'hover:bg-hover',
  secondary: 'bg-muted hover:bg-hover',
  destructive: 'bg-bad-dot text-white shadow-xs hover:opacity-90',
}
const SIZES: Record<Size, string> = {
  sm: 'h-8 px-2.5 gap-1.5 text-[13px]',
  md: 'h-9 px-3 gap-2',
  icon: 'size-9',
  'icon-sm': 'size-8',
}

/** The classes of a button, for links that look like one. */
export function buttonClass(variant: Variant = 'outline', size: Size = 'md', extra?: string): string {
  return cn(
    'inline-flex shrink-0 items-center justify-center whitespace-nowrap rounded-md font-medium transition-colors',
    'disabled:pointer-events-none disabled:opacity-50 aria-disabled:pointer-events-none aria-disabled:opacity-50',
    '[&_svg]:shrink-0',
    VARIANTS[variant],
    SIZES[size],
    extra,
  )
}

type ButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'size' | 'type'> & { variant?: Variant; size?: Size; disabled?: boolean; type?: 'button' | 'submit' | 'reset' }

export function Button({ variant, size, class: cls, type = 'button', ...rest }: ButtonProps) {
  return <button type={type} class={buttonClass(variant, size, typeof cls === 'string' ? cls : undefined)} {...rest} />
}
