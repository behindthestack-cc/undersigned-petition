# Duplicate-signature feedback travels by email, not on-page (anti-enumeration)

The sign form must tell a returning Supporter "you already signed" **without telling an attacker the same thing.** Because signing this petition reveals a political opinion (GDPR special-category data), whether a given email has signed is itself the sensitive fact. If the page varied its response based on whether the email already signed, the submit endpoint would become an **enumeration oracle**: anyone could script a list of emails through it and read back, from the page, who signed.

So the submit endpoint returns a **Uniform Sign Response** — identical in wording, shape, **and timing** whether the email is new, `pending`, or already `confirmed` — and all case-specific feedback ("you already signed," "here is your confirmation link again") travels **only** in the email sent to the submitted address, which only the inbox owner can read.

## Considered Options

- **On-page duplicate message (rejected):** simplest UX — the page just says "you already signed." But that page *is* the enumeration oracle: a direct, scriptable leak of special-category data about any email an attacker cares to test.
- **Email-channel feedback behind a uniform page (chosen):** the page reveals nothing; the inbox does.

## Consequences

- **Email-bomb amplification** is the failure mode of "always email," because the attacker chooses the address. Mitigated by **Notice Suppression**: the already-signed notice and the `pending` resend are sent at most once per email per cooldown window; further re-submits send no mail. The page stays uniform regardless, so suppression leaks nothing.
- **Reject is final against an address:** a `rejected` email that re-submits is never resurrected — otherwise a moderated Supporter bypasses Reject by simply signing again.
- **Withdrawal purges the email,** so a withdrawn Supporter who re-signs is indistinguishable from a newcomer and gets a fresh `pending` Signature. This is a correct consequence of erasure, not a bypass.
- **The Email Job queue is load-bearing for the timing half of the invariant,** not just durability: it moves the email send (the only timing difference large enough to script against) off the request path. The page answers before any mail is sent. Residual sub-millisecond DB-write timing differences are accepted as below the noise floor — engineering true constant-time DB work buys false confidence more than protection.
- **The public Confirmed Count never moves on submit** (new → `pending`, not counted; duplicate → no change), so it cannot serve as an alternative oracle.
