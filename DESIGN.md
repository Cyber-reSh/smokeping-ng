---
name: Smokeping-ng
description: A calm operator console around the SmokePing smoke graph.
colors:
  accent: "#2459d1"
  accent-hover: "#1c4ab3"
  accent-ink: "#ffffff"
  accent-soft: "#ebf1fd"
  ok: "#157f3c"
  ok-soft: "#e6f5ec"
  warn: "#9a4a06"
  warn-dot: "#d97706"
  warn-soft: "#fdf2e1"
  bad: "#c42727"
  bad-soft: "#fdecec"
  bad-ink: "#ffffff"
  none: "#959cab"
  bg: "#ffffff"
  sidebar: "#f7f8fa"
  surface: "#ffffff"
  surface-2: "#f2f4f6"
  nav-active: "#e8ebef"
  line: "#e3e6ea"
  line-strong: "#cfd4da"
  ink: "#111318"
  ink-2: "#5a616d"
  graph-grid: "#eceef1"
  graph-text: "#6a717d"
  dark-bg: "#131417"
  dark-sidebar: "#0f1012"
  dark-surface: "#18191d"
  dark-surface-2: "#202227"
  dark-nav-active: "#24272d"
  dark-line: "#2a2d33"
  dark-line-strong: "#393d45"
  dark-ink: "#e7e8eb"
  dark-ink-2: "#a0a5af"
  dark-accent: "#6f9bff"
  dark-accent-hover: "#8cb0ff"
  dark-accent-ink: "#0b1530"
  dark-accent-soft: "#1b2541"
  dark-ok: "#4fd37f"
  dark-ok-soft: "#13291b"
  dark-warn: "#f3b552"
  dark-warn-soft: "#2e2513"
  dark-bad: "#ff7b7b"
  dark-bad-soft: "#351819"
  dark-bad-ink: "#2a0909"
  dark-none: "#6c727d"
typography:
  headline:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "1.43rem"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.005em"
  title:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "1.14rem"
    fontWeight: 600
    lineHeight: 1.25
    letterSpacing: "-0.005em"
  section:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "1.07rem"
    fontWeight: 600
    lineHeight: 1.25
  body:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.5
  body-strong:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "1rem"
    fontWeight: 600
    lineHeight: 1.5
  label:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "0.86rem"
    fontWeight: 500
    lineHeight: 1.5
  caption:
    fontFamily: "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif"
    fontSize: "0.79rem"
    fontWeight: 600
    lineHeight: 1.25
  mono:
    fontFamily: "ui-monospace, SFMono-Regular, 'Cascadia Mono', Menlo, Consolas, monospace"
    fontSize: "0.92em"
    fontWeight: 400
rounded:
  mark: "1px"
  tag: "4px"
  control: "6px"
  panel: "8px"
  pill: "999px"
spacing:
  xs: "0.25rem"
  sm: "0.5rem"
  md: "0.75rem"
  lg: "1rem"
  xl: "1.5rem"
  xxl: "2rem"
components:
  button:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    padding: "0 0.85rem"
    height: "2.25rem"
  button-hover:
    backgroundColor: "{colors.surface-2}"
  button-primary:
    backgroundColor: "{colors.accent}"
    textColor: "{colors.accent-ink}"
    rounded: "{rounded.control}"
    padding: "0 0.85rem"
    height: "2.25rem"
  button-primary-hover:
    backgroundColor: "{colors.accent-hover}"
  button-pressed:
    backgroundColor: "{colors.accent-soft}"
    textColor: "{colors.accent}"
  button-danger:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.bad}"
  button-danger-hover:
    backgroundColor: "{colors.bad-soft}"
  input:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    padding: "0.35rem 0.65rem"
    height: "2.25rem"
  nav-item:
    textColor: "{colors.ink-2}"
    rounded: "{rounded.control}"
    padding: "0 0.5rem"
    height: "2rem"
  nav-item-active:
    backgroundColor: "{colors.nav-active}"
    textColor: "{colors.ink}"
  state-badge-ok:
    backgroundColor: "{colors.ok-soft}"
    textColor: "{colors.ok}"
    typography: "{typography.label}"
    rounded: "{rounded.tag}"
    padding: "0 0.5rem"
    height: "1.4rem"
  state-badge-degraded:
    backgroundColor: "{colors.warn-soft}"
    textColor: "{colors.warn}"
    typography: "{typography.label}"
    rounded: "{rounded.tag}"
    padding: "0 0.5rem"
    height: "1.4rem"
  state-badge-down:
    backgroundColor: "{colors.bad-soft}"
    textColor: "{colors.bad}"
    typography: "{typography.label}"
    rounded: "{rounded.tag}"
    padding: "0 0.5rem"
    height: "1.4rem"
  state-badge-neutral:
    backgroundColor: "{colors.surface-2}"
    textColor: "{colors.ink-2}"
    typography: "{typography.label}"
    rounded: "{rounded.tag}"
    padding: "0 0.5rem"
    height: "1.4rem"
  tag:
    backgroundColor: "{colors.surface-2}"
    textColor: "{colors.ink-2}"
    typography: "{typography.caption}"
    rounded: "{rounded.tag}"
    padding: "0 0.45rem"
    height: "1.3rem"
  count-badge:
    backgroundColor: "{colors.bad}"
    textColor: "{colors.bad-ink}"
    typography: "{typography.caption}"
    rounded: "{rounded.pill}"
    padding: "0 0.35rem"
    height: "1.25rem"
  row-list:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.control}"
  row:
    padding: "0.6rem 1rem"
  row-hover:
    backgroundColor: "{colors.surface-2}"
  graph-card:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.control}"
    padding: "1rem 1rem 0.9rem"
  dialog:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.panel}"
    padding: "1.5rem"
    width: "min(34rem, calc(100vw - 2rem))"
---

# Design System: Smokeping-ng

## Overview

**Creative North Star: "The Quiet Console"**

Smokeping-ng is an operator console in the category standard of network tools, held to the craft bar of the Cloudflare dashboard and Linear. The smoke graph and the state of each host lead every screen; everything around them is plain, familiar and exact. The interface is light first on white with a cool grey sidebar, and it carries a full graphite dark theme that follows the system setting or the user's choice.

Density is that of a working tool: a 14px base, controls 2.25rem tall, lists as divided rows inside one bordered container, and tabular numbers wherever values line up. One blue carries action, selection and links. Green, amber and red appear only to report state, and every state also has its own shape so it reads without color. Depth is flat: 1px hairlines separate regions, and a shadow appears only on things that float above the page.

The direction names one visual anti-reference, confirmed for this world: the generic AI dashboard with a near-black ground, a mint accent, floating rounded cards on grey and pill tags everywhere.

**Key Characteristics:**
- Light first, with a complete graphite dark theme from the same custom properties.
- One blue for action and selection; state colors reserved for state.
- A shape per state: circle, triangle, square, square outline, rings.
- Divided rows inside one hairline container for every list.
- Flat surfaces; shadows only on overlays.

## Colors

A cool neutral ground with one saturated blue and three state hues, each paired with a soft tint for badges and notices.

### Primary
- **Console Blue** (accent; dark theme: dark-accent): the primary button, links, the focus ring, pressed toggles, the selected check row and the BrandMark tile. Its hover step (accent-hover) darkens in light and brightens in dark.
- **Blue Wash** (accent-soft): the background of pressed toggles, the selected check row, info notices and the agent setup panel.

### State
- **Answers Green** (ok, ok-soft): the answers state mark, its badge and positive test results.
- **Degraded Amber** (warn for text, warn-dot for the mark, warn-soft for tints): degraded hosts, certificate warnings and warning notices. The light theme splits text and mark so amber text keeps its contrast on white.
- **Down Red** (bad, bad-soft, bad-ink): down and cannot-measure states, the alarm count badge, the alarm list, danger buttons, invalid inputs and notable hops in a trace.
- **No-data Grey** (none): the no-data and switched-off rings.

### Neutral
- **Paper White** (bg, surface): the content ground and every container.
- **Sidebar Mist** (sidebar): the sidebar and the sign-in ground.
- **Raised Grey** (surface-2): row hover, table headers, neutral badges and tags, rule previews.
- **Selected Grey** (nav-active): the current page in the navigation and the tree, pressed buttons, an open menu trigger.
- **Hairline** (line) and **Strong Hairline** (line-strong): dividers and container borders; control borders and breadcrumb separators.
- **Ink** (ink) and **Second Ink** (ink-2): text; secondary text, labels, inactive navigation.
- **Graph tokens** (graph-bg, graph-grid, graph-text, graph-smoke, graph-outage, graph-hover, graph-selection): the canvas of the smoke graph, set per theme in the stylesheet. The loss colors of the median line come from the server settings.

### Named Rules
**The One Blue Rule.** Console Blue is the only accent. Action, selection, focus and links use it; no second accent hue exists.

**The State Colors Report State Rule.** Green, amber and red appear only where they report a state, a result or a warning. They never decorate.

**The Token Only Rule.** Every color in the interface comes from a custom property in the stylesheet; light and dark set the same names.

## Typography

**Body Font:** system-ui (with -apple-system, Segoe UI, Roboto, Helvetica Neue, Arial)
**Mono Font:** ui-monospace (with SFMono-Regular, Cascadia Mono, Menlo, Consolas)

**Character:** One system sans at a 14px base, set in steps of about 1.2, weights 400, 500 and 600. Mono appears only for addresses, keys, commands and imported text.

### Hierarchy
- **Headline** (600, 1.43rem, 1.25): the page title in the page header.
- **Title** (600, 1.14rem, 1.25): dialog titles, second-level headings and key figures in the graph statistics.
- **Section** (600, 1.07rem, 1.25): section titles inside a page such as "Problems now" and "Folders", and settings group names.
- **Body** (400, 14px, 1.5): running text; help text holds to 72ch.
- **Body strong** (600, 1rem): host, folder and check names in rows.
- **Label** (500, 0.86rem): state badges, breadcrumbs, graph help, legends and tooltips.
- **Caption** (600, 0.79rem): the sidebar section title, count badges and tags.

### Named Rules
**The Tabular Numbers Rule.** Every place where values line up (statistics, legends, tooltips, tables, row states, badges) uses tabular figures.

**The Sentence Case Rule.** Headings, labels and section titles are written in sentence case at normal tracking.

## Layout

The shell is a two-column grid: a sticky sidebar of 16.5rem and the content beside it. The sidebar holds, top to bottom, the BrandMark with the product name, the page navigation with the alarm count, the add and import actions, the tree of endpoints with the state legend, and a footer with the user, the theme switch, sign out and the version.

Content sits in `main` with 1.5rem 2rem 3rem padding. Pages hold to 64rem; wide pages (overview, graphs, compare) open to 96rem. Each page starts with a page header: breadcrumbs, the title and a muted line on the left, right-aligned actions, a hairline below with 1rem padding and 1.5rem margin.

The spacing rhythm runs in rem steps from 0.25rem to 2rem; rows use 0.6 to 0.7rem vertical and 1rem horizontal padding, and sections are 2rem apart.

Responsive behavior has two breakpoints. At 52rem the sidebar becomes a drawer behind a Menu button in a sticky mobile bar that also shows the alarm count, a scrim covers the page, controls grow to 2.5rem, and check rows and the settings layout stack into one column. At 40rem host and folder rows stack, the graph toolbar switches to its compact variant, and the settings index hides in favor of the search.

## Elevation & Depth

The system is flat. Regions separate by hairlines and by the step from sidebar to content; rows signal hover with Raised Grey. A shadow exists only for elements that float above the page.

### Shadow Vocabulary
- **Overlay** (`box-shadow: 0 10px 30px rgba(17, 19, 24, 0.14), 0 2px 6px rgba(17, 19, 24, 0.08)`; dark: `0 10px 30px rgba(0, 0, 0, 0.5), 0 2px 6px rgba(0, 0, 0, 0.3)`): dialogs, menus, graph tooltips, the sticky save bar of the settings and the mobile drawer.

### Named Rules
**The Overlays Only Rule.** A shadow means the element floats above the page. Containers, rows, cards and buttons at rest carry a hairline and no shadow.

## Shapes

Corners are gently rounded and consistent. Controls, lists, cards, menus, tooltips and notices share one radius (6px). Badges and tags use 4px, larger floating panels (dialog, sign-in card, empty state, save bar) use 8px, and only the count badge is a full pill. Borders are 1px hairlines everywhere; the empty state uses a dashed strong hairline.

State marks carry the state in their geometry: answers a filled circle, degraded a filled triangle, down a filled square, cannot measure a square outline in red, no data a grey ring, switched off a thin faded ring. Disclosure chevrons are drawn with two 1.5px strokes and rotate when open. Icons are drawn on a 16-unit grid in one 1.5px round stroke and inherit the text color. The BrandMark is a 5-unit rounded blue tile carrying a median line with its smoke.

## Components

### Buttons
Familiar and quiet: one height, one radius, every state drawn.
- **Shape:** 6px radius, 2.25rem tall (2.5rem on narrow screens), 0 0.85rem padding, weight 500.
- **Default:** surface with a strong hairline border and ink text; hover turns Raised Grey, active Selected Grey.
- **Primary:** Console Blue fill and border with accent ink; hover steps to accent-hover. One primary per context, such as Add endpoint or Save.
- **Pressed toggle:** Blue Wash with a blue border and blue text.
- **Danger:** red text on surface; hover takes the red tint.
- **Icon:** a square of 2.25rem around a 16px icon.
- **Segmented:** adjacent buttons share borders, outer corners rounded; used for graph ranges.
- **Focus:** a 2px Console Blue outline with 2px offset on every focusable element.

### State badges and marks
- **Badge:** 1.4rem tall, 4px radius, label type, a state mark inside followed by the state word. Answers, degraded and down take their soft tint and state text; others take Raised Grey with Second Ink.
- **Count badge:** a red pill with the number in tabular figures, used for the alarm count.
- **Tag:** a 1.3rem neutral chip with a hairline border; the warning variant takes the amber tint.

### Divided-row lists
The signature container for hosts, folders, checks and paths: one bordered surface with a 6px radius, rows separated by hairlines, hover in Raised Grey.
- **Host row:** name and folder with the address, a state line with badge and numbers, and a compact smoke graph (3.4rem tall) on the right.
- **Folder row:** state mark and name on the left, host counts on the right.
- **Check row:** name, state and actions with a compact graph; the selected row takes Blue Wash and a blue title.

### Inputs / Fields
- **Style:** surface, strong hairline border, 6px radius, 2.25rem tall; labels above in weight 500 at 0.93rem.
- **Hover:** the border darkens to Second Ink.
- **Focus:** a 2px blue outline set inside the border, and the border turns blue.
- **Error:** the border turns red. Checkboxes and radios take the accent color.

### Navigation
- **Sidebar navigation:** rows of icon and label, 2rem tall, Second Ink; hover and the current page take Selected Grey with Ink. The alarm count sits at the right edge.
- **Tree of endpoints:** folders as disclosures with a drawn chevron, hosts as rows with their state mark; the current host is Selected Grey in weight 600.
- **Breadcrumbs:** label type in Second Ink, separated by a slash in Strong Hairline.
- **Mobile:** a sticky bar with the menu button, the BrandMark and the alarm link; the sidebar slides in as a drawer with the overlay shadow over a scrim.

### Menus and dialogs
- **Menu:** a square trigger in button style that opens a list of borderless buttons on a surface with the overlay shadow; a pressed item shows a drawn check mark.
- **Dialog:** an 8px surface with the overlay shadow over a dimmed backdrop, title in Title type, actions right-aligned.

### Graph card and toolbar
- **Graph card:** a surface with a hairline border and 6px radius around the canvas (19rem tall), statistics above in Title-size tabular figures, a legend and help text below.
- **Toolbar:** segmented range buttons and tool groups in one wrapping row. On narrow screens the ranges take short labels on one full-width row and the rarer switches move into the options menu.

### Settings
Divided rows with the readable name, the key and help text, a search with a sticky group index beside it, a blue border on changed inputs, and a sticky save bar with the overlay shadow that collects every change.

## Do's and Don'ts

### Do:
- **Do** take every color from the custom properties, and set the same name in light and dark.
- **Do** pair every state color with its shape, so a state reads without color (WCAG 2.2 AA).
- **Do** put lists into one hairline container with divided rows and Raised Grey hover.
- **Do** use tabular figures for every number that lines up with another.
- **Do** keep controls at 2.25rem with a 6px radius, and grow them to 2.5rem below 52rem.
- **Do** start each page with the page header: breadcrumbs, title, muted line, right-aligned actions over a hairline.

### Don't:
- **Don't** introduce a second accent hue; Console Blue carries all action and selection.
- **Don't** use green, amber or red for decoration or emphasis outside state, results and warnings.
- **Don't** give a resting container, row or button a shadow; shadows belong to overlays.
- **Don't** build the generic AI dashboard: a near-black ground, a mint accent, floating rounded cards on grey, pill tags everywhere.
- **Don't** add uppercase tracked labels above headings; section titles carry the structure.
