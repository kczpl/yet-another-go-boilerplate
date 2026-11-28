---
paths:
  - "internal/platform/web/**"
  - "internal/**/templates/*.html"
---

# Style Guide

The look of the web pages: black, white, and gray, one accent color, the
Inter font, and round corners. The Android template
(`yet-another-android-boilerplate`) has the same look and the same values
in Jetpack Compose. When you change a value here, change it there too.

This file gives the values and the CSS that applies them. `http.md` gives
the rules for the templates and htmx.

## The Look

- Black, white, and gray, with one accent color.
- One font: Inter, in two weights.
- Round corners and thin borders. No shadows and no gradients.
- The dark theme is the default. A light theme exists for the user who
  asks for it.
- Few elements and much empty space. A page has one main action.

## Where the Look Lives

All values live in `internal/platform/web/static/style.css`. A template
uses its classes and never sets a color, a font, or a size. The CSP
forbids a `style=` attribute anyway.

| What | Where |
|---|---|
| Colors | the `--*` variables in `:root` |
| Accent | `--accent`; change it with `just theme "#rrggbb"` |
| Font | `static/fonts/inter-*.woff2` and the two `@font-face` rules |
| Shapes | `--radius-sm`, `--radius-md`, `--radius-lg`, `--radius-full` |
| Spacing | `--space-xs` ... `--space-xl` |
| Components | the classes in `style.css` (see "Components") |
| Favicon | `static/icon.svg`; `just theme` changes its color |

When a page needs a new look, add a class to `style.css` that uses the
variables. Never add a second stylesheet, a CSS framework, or a CDN link.

## Colors

The grays are fixed. Do not change them in an app. Only the accent changes
from app to app.

| Variable | Dark | Light | Use |
|---|---|---|---|
| `--background` | `#131313` | `#FFFFFF` | the page, the top bar |
| `--container` | `#1F1F1F` | `#F3F3F3` | a card |
| `--container-high` | `#2A2A2A` | `#EEEEEE` | a notice, inline code, a selected row |
| `--container-highest` | `#353535` | `#E8E8E8` | a tonal button, a danger button |
| `--border` | `#2C2C2C` | `#E2E2E2` | the thin line around a card, a field, a list row |
| `--text` | `#F3F3F3` | `#131313` | the main text, the fill of the primary button |
| `--text-muted` | `#969696` | `#6A6A6A` | the second text, a label, a section header |
| `--error` | `#FF7164` | `#BA1A1A` | an error message, the label of a danger button |
| `--accent` | `#E9993A` | `#E9993A` | see "The Accent" |
| `--on-accent` | black or white | black or white | the text on the accent |

- Each gray is `light-dark(light value, dark value)`. The `color-scheme`
  of `:root` picks the value.
- A layer that is higher is lighter in the dark theme and darker in the
  light theme: background → container → container-high →
  container-highest.
- `--on-accent` comes from the lightness of the accent: black on a light
  accent, white on a dark accent.
- For a tint, mix a variable with `color-mix()`, as `.notice.error` does.
  Never write a new hex value in a rule.
- A new color role (for example "success") gets a light and a dark value
  as one more `light-dark()` variable, and the same role in the Android
  template.

## The Accent

The default accent is orange `#E9993A`. The accent colors only these
things:

- the brand mark before the name in the top bar, and the favicon
- the selection controls: a checkbox, a radio button, a range
  (`accent-color` on `:root`)
- the progress indicator (`.htmx-indicator`)
- the text cursor (`caret-color`) and the text selection
- the keyboard focus ring (`:focus-visible`)

Text is never in the accent color. A large area is never in the accent
color. The primary button is not the accent: it is black in the light
theme and white in the dark theme.

To change the accent, run `just theme "#2563eb"`. The command writes the
color to `style.css` and to `static/icon.svg`.

## Theme

| Mode | How |
|---|---|
| Dark (the default) | `<html>` without `data-theme` |
| Light | `<html data-theme="light">` |
| System | `<html data-theme="system">` |

- The layout has `<meta name="color-scheme" content="dark">`, so the
  browser draws a dark page before the CSS loads.
- The template has no theme switch. An app that needs one stores the
  choice of the user and renders `data-theme` on `<html>` in
  `layout.html`. Then also change the `color-scheme` meta.
- Check each page in the dark theme first, then in the light theme.

## Type

Inter is the only font. It has the SIL Open Font License; the license is in
`docs/third-party/inter/LICENSE`.

- Regular (400) for the body text. Medium (500) for the titles, the
  labels, and the buttons. Do not use other weights.
- Text at 24 px or larger has a letter spacing of -0.02 em.
- No text in capital letters only.

| Role | Size | Weight | Element |
|---|---|---|---|
| Page title | 24 px (1.5 rem) | Medium, -0.02 em | `h1` |
| Section title | 16 px | Medium | `h2` |
| Body | 16 px | Regular | the body text |
| Small text | 14 px | Regular | `label`, `dl`, `.notice`, `.section-header` |
| Second text | 16 px | Regular, `--text-muted` | `.muted` |
| Button | 14 px | Medium | `button` |

## Shapes and Spacing

| Variable | Size | Use |
|---|---|---|
| `--radius-sm` | 8 px | inline code, a tag, the brand mark |
| `--radius-md` | 16 px | a field, a notice, the answer box |
| `--radius-lg` | 20 px | a card |
| `--radius-full` | a pill | a button |
| `--space-xs` | 4 px | the gap between a title and its text |
| `--space-sm` | 8 px | the gap between a label and its field |
| `--space-md` | 16 px | the gap between fields; the page edge and the card padding on a phone |
| `--space-lg` | 24 px | the page edge and the card padding on a wide screen; the gap between cards |
| `--space-xl` | 32 px | the space below a page title |

- A border is 1 px in `--border`.
- No shadows. The gray steps and the borders separate the layers.

## Components

| Component | Look | Markup |
|---|---|---|
| Primary button | a pill, `--text` fill, `--background` label; one per page | `<button type="submit">` |
| Tonal button | a pill, `--container-highest` fill, `--text` label | `<button class="tonal">` |
| Outlined button | a pill, a `--border` line, `--text` label | `<button class="outlined">` |
| Text button | no fill, `--text-muted` label | `<button class="link">` |
| Danger button | a pill, `--container-highest` fill, `--error` label | `<button class="danger">` |
| Card | `--container` fill, a `--border` line, radius 20 | `<section class="card">` |
| Section header | `--text-muted`, small text, above a card or a group | `<p class="section-header">` |
| Group of rows | rows in one card, no lines between the rows | `<ul class="rows">` in a `.card` |
| List of items | rows in one card, a thin line between the rows | `<ul class="notes">` in a `.card` |
| Field | a label above a box with radius 16, a `--border` line, no fill | `<div class="field">` with `label` and `input` or `textarea` |
| Notice | `--container-high` fill, radius 16 | `<p class="notice">`, `<p class="notice error">` |
| Empty state | centered `--text-muted` text in a box with a border | `<p class="empty muted">` |
| Progress | an accent ring in the button while htmx waits | `<span class="htmx-indicator" aria-hidden="true">` |
| Page head | the page title and one line below it | `<header class="page-head">` |

- A hover lays 8% of the label color over the fill of a button. Each
  button style sets `--fill`; a new style sets it too.
- A disabled button has 50% opacity.
- `.dashboard` puts the cards in two columns on a wide screen. `.narrow`
  limits a page to 36 rem. `.auth` centers a small form.

A card with a form, as a feature section:

```html
<section id="toys-section" class="card">
  <h2>Toys</h2>
  <p class="muted">The second line of the section.</p>
  {{with .Error}}<p class="notice error">{{.}}</p>{{end}}
  <form method="post" action="/toys"
        hx-post="/toys" hx-target="#toys-section" hx-swap="outerHTML">
    <div class="field">
      <label for="toy-name">Name</label>
      <input id="toy-name" name="name" required>
    </div>
    <button type="submit">Add toy<span class="htmx-indicator" aria-hidden="true"></span></button>
  </form>
</section>
```

## htmx and the Look

- The swap target is the whole `.card` section with its `id`. A fragment
  renders the same section with the same classes, so a swap does not
  change the look.
- htmx adds `.htmx-request` to the element that sends the request. The CSS
  dims it to 60% after 0.1 s, so a quick swap does not flicker.
- The layout sets `includeIndicatorStyles: false`, because the CSP blocks
  the inline styles of htmx. `style.css` gives `.htmx-indicator` its look.
- `attributesToSettle` leaves out `style`. Change a look with a class,
  never with a `style` attribute.
- The shared alert `#request-error` uses `.notice.error`. `static/app.js`
  shows it when a request fails.

## Icons

- Material Symbols, outlined, weight 400, 24 px.
- Paste the SVG of the icon into the template with `fill="currentColor"`,
  so the icon has the color of the text next to it. Never use the accent
  for an icon, except in an accent control.
- The CSP allows SVG markup, but not a `style` attribute in it.

## Check the Look

- Open each changed page in a browser, in the dark and the light theme
  (`data-theme="light"` on `<html>`), at a phone width and a wide width.
- The browser console must show no CSP error.
