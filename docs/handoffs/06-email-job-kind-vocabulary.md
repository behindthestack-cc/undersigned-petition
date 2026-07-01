# Handoff 6 — One home for the email-job "kind" vocabulary (Worth exploring)

**Give the enqueuer↔worker protocol a shared typed vocabulary and a single enqueue path.**

## Problem (leaky seam / stringly-typed protocol)

The set of email-job kinds — `"confirmation"`, `"already_signed"`, `"already_on_file"` (plus the suppression key
`"confirmation_resend"`) — is a contract shared by the producer and the worker, but it exists only as **bare string
literals in every layer**:

- **Producer (service):** `service/signing.go:130` (`"already_signed"`), `:135` (`"already_on_file"`).
- **Producer (store):** `'confirmation'` hard-coded in three separate INSERTs — `store/signature.go:134`
  (`CreateSignaturePending`), `:360` (`ReissueConfirmation`), `:444` (`ResendPendingConfirmation`); notice jobs via
  `EnqueueNoticeSuppressed` (`:459`).
- **Consumer (worker):** `dispatch` re-lists the same three strings in a `switch job.Kind`
  (`worker/email_worker.go:75-84`), each mapping to a distinct `domain.Mailer` method; unknown kinds fail only at
  runtime via `default:` (`email_worker.go:86`).

There is no shared `const`/enum. The `ConfirmationPayload` JSON schema (`store/signature.go:20-24`) is likewise a
hidden contract: the store marshals it, the worker unmarshals it — coupled only by a struct in package `store` that
`worker` imports.

Deletion test **passes**: a shared kind enum + a single enqueue method concentrates the protocol in one place.

## Enqueue-in-tx is already clean (do NOT redesign it)

The enqueue-in-same-tx invariant is genuinely enforced — `INSERT INTO email_jobs` sits inside the same `tx` as the
signature/token INSERTs (`store/signature.go:93-141`), and the plaintext token travels only via the job payload,
never stored on the signature. The worker (`Step`/`Run`/`dispatch` over a 3-method `emailJobStore`) is a proper deep
module with a crash-safe processing lease (`ClaimEmailJob` `signature.go:224`, `processingLease` `:218`). Leave that
alone. Minor note: `Step` swallows send errors and returns `nil` with only a `log.Printf` (`email_worker.go:44-55`)
— a post-send `MarkEmailJobDone` failure re-sends on next claim, but the lease bounds the blast radius.

## Solution direction

A typed kind set in `domain` (e.g. `domain.EmailKind` consts) and a single store enqueue method keyed on it, so the
worker `switch` and the store INSERTs reference the same constants. Consider where `ConfirmationPayload` should live
so both `store` and `worker` share it deliberately, not incidentally.

## Wins

Protocol concentrated in one module · kind mismatch caught at compile time · leverage: one enqueue path, N producers.
