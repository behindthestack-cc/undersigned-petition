# Transactional email via Amazon SES behind a Mailer interface

> **Referenced by ADR-0035.** The `Translator` port follows this ADR's shape, but **not its EU
> residency reasoning**: translation carries only already-published text and no Supporter PII, so
> the residency line that pins SES to an EU region does not bind that flow.

All transactional email goes through a single **Mailer** interface (`Send(ctx, msg) error`), with Amazon SES (EU region) as the implementation. The interface exists so the provider can be swapped (we evaluated Brevo first) without churning the codebase. We deliberately do **not** send via the VPS's own SMTP/sendmail — a fresh VPS IP has no sender reputation, so confirmation mail would land in spam and silently tank the confirmed count.

## Consequences

- Email is sent **asynchronously and durably**: the sign request writes the Signature row and enqueues an Email Job in the same transaction, and a background Worker sends with retries, so a process restart never loses a confirmation email.
- New SES accounts start in the **sandbox** (sends only to pre-verified recipients); production access must be requested early or real Supporters never receive confirmation mail.
- Domain verification (SPF/DKIM/DMARC) and eventual bounce/complaint handling are required to protect sender reputation.
