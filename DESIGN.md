---
name: Smokeping-ng
description: A calm operator console around the SmokePing smoke graph, in the shadcn/ui style on Tailwind 4.
colors:
  background: "#ffffff"
  foreground: "#09090b"
  sidebar: "#fafafa"
  card: "#ffffff"
  popover: "#ffffff"
  muted: "#f4f4f5"
  muted-foreground: "#63636b"
  hover: "#f1f1f3"
  border: "#e4e4e7"
  input: "#d9d9de"
  field: "#8f8f98"
  primary: "#18181b"
  primary-foreground: "#fafafa"
  brand: "#2459d1"
  brand-soft: "#ebf1fd"
  ring: "#2459d1"
  ok: "#157f3c"
  ok-dot: "#16a34a"
  ok-soft: "#e8f6ee"
  warn: "#8f4405"
  warn-dot: "#d97706"
  warn-soft: "#fdf3e3"
  bad: "#b91c1c"
  bad-dot: "#dc2626"
  bad-soft: "#fdecec"
  none: "#6b7280"
  none-dot: "#a1a1aa"
  dark-background: "#09090b"
  dark-foreground: "#fafafa"
  dark-sidebar: "#0c0c0f"
  dark-card: "#111114"
  dark-popover: "#18181b"
  dark-muted: "#1f1f23"
  dark-muted-foreground: "#a1a1aa"
  dark-border: "#27272a"
  dark-input: "#3f3f46"
  dark-primary: "#fafafa"
  dark-primary-foreground: "#18181b"
  dark-brand: "#7aa3ff"
  dark-brand-soft: "#18223b"
  dark-ok: "#4fd37f"
  dark-ok-soft: "#10251a"
  dark-warn: "#f3b552"
  dark-warn-soft: "#2b2213"
  dark-bad: "#ff8080"
  dark-bad-soft: "#321718"
typography:
  page-title:
    fontFamily: "'Inter Variable', system-ui, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 600
    lineHeight: 1.3
    letterSpacing: "-0.015em"
  section:
    fontFamily: "'Inter Variable', system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 600
    lineHeight: 1.4
  body:
    fontFamily: "'Inter Variable', system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.5
  label:
    fontFamily: "'Inter Variable', system-ui, sans-serif"
    fontSize: "0.93rem"
    fontWeight: 500
    lineHeight: 1.4
  caption:
    fontFamily: "'Inter Variable', system-ui, sans-serif"
    fontSize: "0.86rem"
    fontWeight: 400
    lineHeight: 1.4
  mono:
    fontFamily: "ui-monospace, SFMono-Regular, 'Cascadia Mono', Menlo, Consolas, monospace"
    fontSize: "0.92em"
    fontWeight: 400
rounded:
  tag: "4px"
  control: "6px"
  card: "12px"
  pill: "999px"
spacing:
  xs: "0.25rem"
  sm: "0.5rem"
  md: "0.75rem"
  lg: "1rem"
  xl: "1.5rem"
  xxl: "2rem"
components:
  button-default:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.primary-foreground}"
    rounded: "{rounded.control}"
    height: "2.25rem"
  button-outline:
    backgroundColor: "{colors.background}"
    textColor: "{colors.foreground}"
    rounded: "{rounded.control}"
    height: "2.25rem"
  button-ghost:
    textColor: "{colors.foreground}"
    rounded: "{rounded.control}"
    height: "2.25rem"
  button-destructive:
    backgroundColor: "{colors.bad-dot}"
    textColor: "#ffffff"
    rounded: "{rounded.control}"
    height: "2.25rem"
  input:
    backgroundColor: "{colors.background}"
    textColor: "{colors.foreground}"
    rounded: "{rounded.control}"
    height: "2.25rem"
  card:
    backgroundColor: "{colors.card}"
    rounded: "{rounded.card}"
    padding: "1rem"
  chip:
    rounded: "{rounded.pill}"
    height: "1.75rem"
  count:
    backgroundColor: "{colors.bad-dot}"
    textColor: "#ffffff"
    rounded: "{rounded.pill}"
---

# Design System: Smokeping-ng

## Overview

**North star: "The Quiet Console".** Smokeping-ng is an operator console built in the shadcn/ui style: zinc greys for the frame, black as the colour of action, one blue for links, focus and selection, and green, amber and red only where they report state. The smoke graph and the state of each host lead every screen. Everything around them is plain, familiar and exact, in the manner of Linear and Vercel.

The interface is light first and has a complete dark theme from the same custom properties. It follows the system setting until the user picks Light or Dark in the account menu.

**Key characteristics**
- Tailwind 4 utilities on custom properties; light and dark set the same names.
- Black primary buttons, one blue for links, focus and selection.
- State as a mark with its own shape and colour (circle answers, triangle degraded, square down, outlines for cannot measure, no data and off) plus a word; colour never stands alone.
- Cards with a 12px radius for hosts and folders, 6px for controls.
- The command palette (Ctrl K) and keyboard shortcuts reach every host and page.

## Colors

Every colour is a custom property in `web/src/ui/theme.css`, mapped to Tailwind with `@theme inline`. Light sits on `:root`, dark on `[data-theme='dark']` and on `prefers-color-scheme: dark` while no choice is stored.

### Frame
- **background / foreground:** the page and its text.
- **sidebar:** the sidebar ground, one step off the page.
- **card / popover:** cards, and menus, dialogs and toasts that float above the page.
- **muted / muted-foreground:** quiet grounds (segmented controls, skeletons, avatar) and secondary text.
- **hover:** the hover ground of rows and ghost buttons.
- **border / input:** hairlines of cards and regions; borders of buttons, and of cards under the pointer.
- **field:** the border of text fields and selects. It holds a contrast of 3 to 1 against the card and the page in
  light and dark, so the edge of a field reads without its label; `web/src/ui/theme.test.ts` checks it.

### Action
- **primary / primary-foreground:** the default button, the chosen filter chip, the current segment. Black in light, white in dark.
- **brand / brand-soft:** links, the focus ring (`ring`), the current page and host, the BrandMark.

### State
- **ok, warn, bad, none:** text in the colour of a state; each has a `-dot` for the mark and a `-soft` for tinted grounds (banners, chips, badges).
- **Graph tokens (`--graph-*`):** the canvas of the smoke graph. `readPalette` in `web/src/graph/draw.ts` reads them by name; the loss colours of the median line come from the server settings.

### Rules
- **One blue.** Brand blue is the only hue beyond black and the state colours.
- **State colours report state.** Green, amber and red appear where they report a state, a result or a warning.
- **Tokens only.** Components use the Tailwind names of the tokens (`bg-card`, `text-muted-foreground`, `bg-bad-soft`); raw hex values live in `theme.css` alone.

## Typography

**Font:** Inter Variable, bundled with `@fontsource-variable/inter`, on a 14px root. Weights 400, 500 and 600.
**Mono:** the system mono, for addresses, keys, commands and imported text.

- **Page title** (600, 1.25rem, tight tracking): the title in the page header.
- **Section** (600, 1rem or 0.875rem): section titles such as "Problems now", "Answer cleanly", "Folders".
- **Body** (400, 14px): running text; help text holds to the reading width.
- **Label** (500): field labels, button text, host names in cards.
- **Caption** (400, 0.86rem or 0.75rem, muted): addresses, counts, the line under a card.
- **Numbers:** the `num` utility sets tabular figures wherever values line up.

Headings, labels and buttons are written in sentence case.

## Layout

The shell is a sidebar of 16rem beside the content. The sidebar holds, top to bottom: the BrandMark with the product name, the search button with Ctrl K, the page navigation with the red alarm count, the "Hosts and folders" header with Add host, New folder and Import, the filter field, the tree, the state legend, and the account row with the account menu.

Below the `lg` breakpoint the sidebar becomes a drawer over a scrim, opened from a sticky header that also carries search and the alarm count. From `2xl` on the sidebar is 18rem wide. The tree in it is one stop for the Tab key; the arrow keys move between its rows.

Pages sit in `Page` (`web/src/ui/Page.tsx`) with 1.5rem side padding. Pages of text and forms hold to `--page-max` (1400px); pages of graphs and cards (overview, folder, host, Compare) pass `wide` and use the screen up to `--page-max-wide` (2400px). Each page starts with `PageHeader`: breadcrumbs, title, a muted line, actions on the right, a hairline below; the header also names the page in the browser tab. Sections are 2rem apart; cards sit in grids with a 1rem gap and take as many columns as fit (`--card-min`, `--card-min-large`, `--row-min`).

The main graph is `--graph-height` tall: it grows with the height of the window between 11rem and 44rem. The `short` variant (a window up to 30rem high) lets the sticky header scroll away and tightens the page header, so the content keeps the screen. The layout values above are custom properties next to the colours in `theme.css`.

## Elevation

Mostly flat. Cards carry a hairline and `shadow-xs`; hover raises them to `shadow-sm` and a stronger border. Menus, popovers, dialogs and toasts carry `shadow-lg`. The drawer carries `shadow-xl`.

## Shapes

Controls, inputs and menus use 6px; cards and dialogs use 12px; badges use 4px; filter chips, counts and dots are round. Borders are 1px. Icons are drawn on a 16-unit grid in one 1.5px round stroke and inherit the text colour.

## Components

The components live in `web/src/ui/` and are built on Preact with native elements.

- **Button** (`Button.tsx`): variants default, outline, ghost, secondary, destructive; sizes sm, md, icon, icon-sm. `buttonClass()` gives the same look to links.
- **Controls** (`Controls.tsx`): `Dot`, `Badge`, `Count`, `Switch` (role switch), `Segmented` (pressed buttons in a group), `Tabs` (arrow keys, Home, End), `Kbd`, `Skeleton`, `Card`, `Empty`.
- **Menu and Popover** (`Menu.tsx`): a trigger with `aria-haspopup`, arrow keys, Home and End, Escape returns focus to the trigger.
- **Dialog** (`Dialog.tsx`): native `<dialog>` with `showModal`, always in the middle of the screen, with a title, an optional description, a footer, an optional form. `wide` gives longer forms and lists more room; title and actions stay while the body scrolls. Forms never open as a panel from the side. A click beside the dialog closes it while nothing was typed; afterwards only its buttons and Escape do. Closing returns the focus to the control that opened it.
- **Feedback** (`Feedback.tsx`): `confirmAction` (with type-to-confirm for deletions that take hosts with them), `toast` (errors stay until closed, others close after `TOAST_SECONDS`), `Field`, `CopyField`, `inputClass`.
- **Page** (`Page.tsx`): `Page`, `PageHeader`, `SectionTitle`.

### Host card
A card with the state dot, name, folder and address on the left, the median and the loss on the right in tabular figures, and the compact smoke graph below (taller for hosts that need attention). A host with a problem or an alarm gets a line with its state in words underneath. Loss of a host that answers stays in the muted text colour.

### Host row
The short form of the card for long lists: state dot, name, folder and address, median and loss in one row without a graph.

### Folder or host
A host is a state mark and its name. A folder is the filled folder symbol with the worst state of its hosts as a mark at its corner, its name set stronger (`FolderGlyph`). The same pair appears in the sidebar, the search, the folder cards and the folder page title. A folder card sits on the sidebar ground, names the worst hosts in trouble and ends with a chevron; it never carries a graph.

### Overview
State chips filter the hosts (`?state=`), the segmented range sets the graph span (`?range=`). Without a filter: "Problems now" as large cards, then the folders, then "Answer cleanly" and "No data or off" as small cards or, with the view "Compact", as host rows. A narrow screen starts with Compact, a wide one with Graphs; the choice is remembered. Folder pages list subfolders above hosts; the line under the name of a folder gives every count the colour of its own state.

### Trash
Deleted folders, hosts and checks share one list: symbol, name, what comes back with it and where it was. "Restore" is the plain button, "Delete for good" the quiet red one behind a confirmation. Deleting something that lands here needs no typed name.

### Satellites
A satellite is a card that says how far its setup is in three numbered steps (install, connected, choose what it measures); finished steps turn into ticks, and a working satellite keeps only its state line and controls. The commands appear inside step 1, one system at a time, wrapped so they can be read before running. A small picture explains who connects to whom; it is open while there is no satellite.

### Command palette
A dialog with a combobox: hosts with their state and numbers, folders, pages and actions, ranked by word starts. Ctrl K or `/` opens it, `?` shows the keyboard shortcuts.

## Do's and Don'ts

### Do
- Take every colour from a token and set it in light and dark.
- Pair every state colour with a word or a shape.
- Use `confirmAction` for anything that deletes, and `toast` to report a result.
- Use tabular figures for numbers that line up.
- Keep every control reachable by keyboard with a visible focus ring.
- Give a small text link or switch the `touch-area` utility, so it is easy to hit on a touch screen.
- Ask before a page with unsaved input is left (`useLeaveGuard` in `web/src/router.ts`).

### Don't
- Add a second accent hue.
- Use green, amber or red for decoration.
- Use `window.confirm`, `window.prompt` or `alert`.
- Put a shadow on a resting row or button.
- Build the generic AI dashboard: neon accents, gradients, glass, floating cards on dark grey.
