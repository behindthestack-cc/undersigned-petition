# The email-job "kind" is one typed vocabulary in `domain`, enqueued through one path

The set of email-job kinds — `confirmation`, `already_signed`, `already_on_file` — is a contract
shared by the producer (the store, four enqueue sites) and the consumer (the `Worker` dispatch). It
used to exist **only as bare string literals in every layer**: three hard-coded `'confirmation'`
INSERTs plus a `kind`-parameterised notice INSERT in `store`, and a `switch job.Kind` re-listing the
same three strings in `worker`, coupled to nothing but each other. An unknown kind failed only at
runtime via the worker's `default:`.

This ADR names that vocabulary as `domain.EmailKind` and routes every producer through a single
INSERT path, so a kind mismatch is a compile error on the producer side and the worker switches on
the same constants the producer enqueues.

**Two vocabularies, not one.** There are two string sets in this area and they overlap by
coincidence, not identity:

- **Email kind** (`domain.EmailKind`) — what the **Worker** dispatches on: `confirmation`,
  `already_signed`, `already_on_file`. A closed set; each value maps 1:1 to a `Mailer` method.
- **Suppression kind** — the dedupe key in `notice_suppression`: `confirmation_resend`,
  `already_signed`, `already_on_file`. `confirmation_resend` is **suppression-only** and must never
  reach `email_jobs.kind`; a `confirmation` resend is enqueued as an `EmailKind` of `confirmation`
  but suppressed under the *separate* key `confirmation_resend`.

Folding both into one enum would create an illegal state: an `EmailKind` value
(`confirmation_resend`) that hits the worker's `default:` and fails — exactly the runtime failure
this change removes. So they stay distinct types. Only `EmailKind` is typed now; suppression keys
remain strings (see Considered Options).

## Considered Options

- **`EmailKind` in `domain`, `string`-based (chosen).** It sits beside the sibling string-enums
  `SignatureStatus`/`VerificationMethod` and the `Mailer` interface it is 1:1 with — all already in
  the `domain` leaf. `store` and `worker` both already import `domain`, so no cycle. Constants:
  `EmailConfirmation`, `EmailAlreadySigned`, `EmailAlreadyOnFile`. DB string values are unchanged
  (`"confirmation"`, `"already_signed"`, `"already_on_file"`) — no migration.

- **Layered enqueue: one private INSERT helper + typed wrappers (chosen).** The genuine win —
  "one enqueue path, N producers" — is a *single* `INSERT INTO email_jobs`, which was copy-pasted
  across four sites. A private `enqueueEmailJob(tx, kind, address, payload, now)` becomes the only
  place that statement lives (it takes the caller's `tx`, since three of four sites enqueue inside a
  larger transaction). Typed wrappers own the kind↔payload pairing: confirmation carries a required
  `ConfirmationPayload`, a notice carries none. So it is not representable to enqueue a confirmation
  without its token payload, or a notice with a stray one.

- **A single generic public `Enqueue(kind, payload []byte)` (rejected).** One method keyed on kind
  looks like the tidy answer, but the payloads are not uniform (`confirmation` carries a typed,
  variably-shaped `ConfirmationPayload`; notices carry `{}`). A single `[]byte` method just
  relocates the stringly-typed coupling into stringly-typed bytes — every caller hand-marshals JSON
  and the kind↔payload invariant goes unchecked. The layered approach gets the single INSERT path
  *and* the typed pairing.

- **`ConfirmationPayload` moved to `domain` (chosen).** It is the wire contract between producer and
  worker; parking it in the producer's `store` package left the worker importing a *data* type from
  `store`. It now sits beside `EmailKind` as one vocabulary. (The `EmailJob` row type stays in
  `store` — it is a legitimately store-owned DB row, not a wire payload.)

- **`EmailJob.Kind` typed as `EmailKind`, worker `default:` kept (chosen).** `database/sql` scans a
  TEXT column into the named type unchanged, so the worker switches on the enum end-to-end. The
  `default:` arm is **kept** as a runtime guard: `Kind` is populated from DB data (old rows,
  hand-written rows, a future kind not yet handled), which no producer-side enum can constrain. The
  compile-time safety is on the producer; the `default:` is the consumer's defense.

- **Suppression kinds left as strings (chosen/deferred).** This change is scoped to the
  enqueuer↔worker seam; suppression keying never crosses into the worker and has a smaller blast
  radius. Typing it now would widen the change and re-introduce the "one string, two types"
  confusion (`already_signed` as both a suppression key and an `EmailKind`). One coupling is made
  explicit instead: at the notice enqueue site, where a string is simultaneously the suppression key
  and the job kind, the suppression key is **derived** from the typed `EmailKind` (`string(kind)`)
  rather than being an independent literal, so the two cannot drift.

- **Redesign the queue mechanics (rejected/out of scope).** The enqueue-in-same-transaction
  invariant, the crash-safe claim/lease/retry, and `Step`'s send-error handling are already sound
  and are deliberately untouched. This ADR only concentrates the *vocabulary and the enqueue
  statement*.

Complements [ADR-0006] (SES behind the `Mailer` interface) and [ADR-0007]
(duplicate-feedback-by-email), which define *why* these kinds exist; this ADR fixes *how the kind is
typed and enqueued*.

[ADR-0006]: 0006-ses-behind-mailer-interface.md
[ADR-0007]: 0007-duplicate-feedback-by-email-not-on-page.md
