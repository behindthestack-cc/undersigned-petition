# Form controls are visible by default via a base-layer element style

The admin petition page shipped a signature-goal `<input>` that was clickable but **invisible**: it
carried no CSS class, and because Tailwind's Preflight resets input borders to none, a class-less
text control renders with no border or background. Every *other* input in the app looked fine only
because each one repeats an appearance utility string (`border border-[#aaa] p-2 text-sm
font-[inherit]`) inline — so styling was copy-pasted per input, and the one input where it was
forgotten disappeared. Buttons already avoid this trap (they are component classes: `.btn`,
`.btn-primary`), but form controls had no shared style at all.

## Decision

**Give text-entry form controls a visible default in `@layer base` in `src/app.css`, so a control
with no utility classes still renders visibly. Appearance lives in the base layer; templates only add
layout.**

- **Base-layer element default, not a component class or a lint rule.** The default is attached to
  the elements themselves (`@layer base`), so an input no one styled — including ones not written
  yet — is visible automatically. A `.form-input` component class was rejected: it still has to be
  *remembered* on every input, which is the exact omission that caused this bug. A lint/CI check was
  rejected as enforcement-after-the-fact where prevention is available.
- **Positively enumerated scope.** The default targets `input[type=text|email|number|password|
  search|tel|url]`, `textarea`, and `select`. `checkbox`, `radio`, `file`, `hidden`, and `submit`
  are *excluded*, so a new checkbox never inherits a text-field border. Enumerating what gets the
  style (rather than `input:not(...)` exclusion chains) matches how Preflight itself scopes form
  resets and stays predictable as new controls are added.
- **Bordered look, matching the rest of the system.** The default is a solid **`border-black`**
  on white with padding and `font-[inherit]` — consistent with the `border-black`/`shadow-card`
  cards and buttons — plus the same accent focus ring every interactive control uses
  (`focus: outline-none; box-shadow: var(--shadow-focus)`). The old thin `#aaa` gray was rejected:
  it is the palest treatment in an otherwise high-contrast system, and a class-less input going fully
  invisible is the extreme failure of that same weak-contrast choice.
- **Border + accent focus ring, nothing more.** No `disabled` or `invalid` styling is specified —
  the app uses neither today; add them when a real case appears.
- **The base layer is the single source of truth for input appearance.** Existing inputs must have
  their redundant appearance utilities (border/padding/font/background) stripped so they defer to the
  base default rather than overriding it back to gray. Templates keep only genuinely per-control
  concerns: layout (`w-full`, `size`), `sr-only` on file inputs, `accent-accent` on checkboxes, and
  Alpine `x-on:` handlers. **Base owns appearance; the element owns layout.**

## Considered options

- **`.form-input` component class — rejected.** Deduplicates the utility string but still relies on a
  human adding the class to every input; same failure mode as the bug being fixed.
- **Lint/CI check for class-less inputs — rejected.** Detects the omission instead of preventing it,
  and adds machinery where a one-time base rule suffices.
- **Keep thin `#aaa` gray as the default — rejected.** Lowest churn, but perpetuates the weak-contrast
  choice that let an input vanish, and stays inconsistent with the bordered cards and buttons.
- **Broad `input {}` + `:not()` exclusions — rejected** in favor of positive enumeration, which is
  more predictable and won't accidentally style future control types.

## Consequences

- `src/app.css` gains a base-layer rule; the served `internal/web/static/css/app.css` must be
  regenerated with `npm run build:css` (never hand-edited).
- The ~13 existing inputs across the admin and public templates get their appearance utilities
  stripped down to the base default — a phased cleanup that can follow the base rule landing. Until an
  input is cleaned up, its inline `border-[#aaa]` keeps overriding the new default, so the two looks
  coexist during the transition.
- The invisible signature-goal input at `admin_petition.html` becomes visible as a side effect of the
  base default, not as a one-off patch.
