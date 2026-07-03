# The public projection of a Signature is its own type with no Email field

The only shape that crosses into public rendering is `domain.PublicSignature`
(`Name, Country, Profession, Comment`). It **has no Email field, by design** — so the invariant
*Email is never public* (CONTEXT.md) is enforced by the data's shape, not by discipline in each
template. `store.ListPublishedNames` scans rows directly into `[]domain.PublicSignature`; the web
public page holds `[]domain.PublicSignature` and renders it. A reflection test
(`internal/domain/signature_test.go`) asserts the type has no `Email` field and fails CI, citing
the invariant, if one is ever added.

The line is: **the email value never enters the struct the public page receives, so it cannot leak.**
Go *code* touching `.Email` on this type is a compile error; `html/template` is reflection-based at
runtime, so template access is caught at render, not compile — but the guarantee that matters
(email is simply absent from the public payload) holds regardless, because there is exactly one
place that builds the projection and its output type structurally omits Email.

This complements [ADR-0003] (two-gate publication decides *which* Signatures appear); this ADR fixes
*what fields* a public Signature can carry. Email is excluded here even for a consented, published
Signature.

## Considered Options

- **A distinct `PublicSignature` type with no Email (chosen).** The public path was already
  email-free — but only by coincidence: `ListPublishedNames` happened to return a struct without an
  Email field. Nothing named the rule, and adding `Email` to that struct (or pointing the public
  page at the admin `SignatureRow`, which carries Email) would have silently leaked it. A named
  domain type plus a guard test converts an accident of shape into a stated, tested invariant.

- **Type lives in `domain`, not `service` (chosen).** `PublicSignature` is a projection of the
  **Signature** entity — domain vocabulary — so it lives in `internal/domain` beside the other core
  types, even though existing view/command types (`service.PublicView`, `service.SignCommand`) sit
  in `service`. `domain` is the dependency leaf; `store` already imports it, so the store can
  produce the projection directly.

- **Store scans directly; `store.PublishedName` deleted (chosen).** Because the type is in the
  `domain` leaf, `store` returns `[]domain.PublicSignature` straight from the row scan. Keeping a
  separate `store.PublishedName` and mapping it to `PublicSignature` in `service` would add a second
  email-free struct and a hand-written map with no extra safety — both structs already lack Email.

- **Rely on the coincidence (rejected).** Leaving the public path email-free-by-shape with no named
  type and no test is the status quo. It is one careless edit away from a privacy breach and gives a
  reviewer nothing to point at.

- **Build the full web↔store seam now (rejected/deferred).** The originating handoff proposed
  service-owned view types for *every* page (list, detail, filter, stats, error mapping) so `web`
  stops importing `store` entirely. For an app this size that is mostly a dependency-direction
  cleanup — ceremony without a concrete failure it prevents, since the admin `store.*` types are
  already curated shapes and Email is shown there legitimately. Only the public-projection slice
  carries a real, domain-critical invariant, so only that slice is built. The rest stays deferred
  until a second concrete reason (e.g. testing `service` without SQLite) appears.

[ADR-0003]: 0003-two-gate-publication.md
