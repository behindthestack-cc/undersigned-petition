# Versioned Petition Body with per-signature version stamp

> **Amended by ADR-0034 and ADR-0038.** A Petition Version is now minted on **Publish**, not on
> every edit — the Petition has a Working Copy, and minting a legally load-bearing Version to fix
> a comma dilutes exactly the evidence this ADR protects. And a Version's immutability covers its
> **source-locale document only**: non-source locales get the full working/published staging,
> because the rendered locale is presentation, not identity.

The Petition Body is admin-editable, which creates an integrity question: what statement did each person actually sign? Every edit creates a new immutable **Petition Version**, and each **Signature** stores the Petition Version it was signed under — so "what did this person endorse?" is always answerable, which is the entire integrity basis of a petition if the wording is ever disputed.

## Consequences

- A cheap integer FK per Signature makes the "we changed the wording after I signed" challenge answerable with evidence.
- Pairs with the Audit Log (who changed the text, when) and lets the public page show "last updated on X".
- Mild overkill if the Admin only ever fixes typos — but it makes that discipline auditable rather than trust-based.
