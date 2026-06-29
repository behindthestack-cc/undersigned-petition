# Reject (soft-delete) vs Withdrawal (erasure) are distinct operations

Removing a Signature happens two ways with deliberately opposite semantics. **Reject** is admin moderation: a reversible soft-delete that *retains* PII, excludes the Signature from the count and public list, and can be undone — preserving evidence if the count is ever challenged. **Withdrawal** is the Supporter's GDPR erasure: it *destroys* PII, leaves only an anonymized Tombstone, and is irreversible. Conflating them would either prevent honoring erasure (audit-driven soft-delete keeps data) or destroy moderation evidence (erasure removes it).

## Consequences

- Both remove the Signature from the Confirmed Count, but for different reasons (moderation vs retraction).
- The Tombstone exists so totals reconcile and the count's integrity stays provable after erasure.
- A genuine erasure request must route to Withdrawal/Purge, never to Reject.
