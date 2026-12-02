# Publish is one operation; the rev pins what was validated

ADR-0038 decided that Publish is the only act on the editor screen and that it takes the rev. The
code still did it the ADR-0019 way: the Publish form re-posted the whole document, the handler saved
it and then published it in two transactions, and the rules were split across web, `blocks` and
service. The Article Publish check also ran on a JSON string, so any JSON body passed.

We decided that each entity has **one Publish operation**, `(entity, rev, actor)`:

- the service loads the Working Copy, checks the rev, validates the document and, for an Article,
  makes the slug;
- the store's audited transaction checks the rev **again**, then promotes the Working Copy (or, for
  the Petition, mints a Version) and writes one Audit Log entry.

Nothing is saved on the way, and the form posts no document.

## Decisions bundled here

- **Validating outside the transaction is sound because the rev pins the bytes.** Each Working Copy
  write raises the rev. So if the rev is unchanged inside the transaction, the stored bytes are the
  ones that were validated. The service keeps the slug and the clock (ADR-0042), and the store keeps
  the transaction. Validating inside the store was rejected because it would move slug generation
  and its uniqueness lookups into the store.
- **The rules are one `blocks` function over the stored document**, which returns a reason from a
  closed set: no title, no Visible Text, an Image with neither alt text nor the decorative mark, or
  an unsupported schema. The Petition runs the same rules without the title rule. It gains the
  Visible Text rule, which its old `body != ""` check on raw JSON was meant to provide and did not.
- **A Publish with nothing to publish writes nothing**: no promotion, no Version, no audit entry.
  "Nothing" is decided by each entity's own Unpublished changes rule, and a Draft always publishes.
  Before this, publishing an up-to-date Petition minted a duplicate Version. A Version is evidence
  of what a Supporter endorsed (ADR-0005), and a copy minted for nothing dilutes that evidence.
- **Refusals and conflicts reach the Admin by POST-redirect-GET**: a 303 to the editor with a code
  from the closed set, shown as a localised banner. A bare-text 422 page was rejected for three
  reasons:
  - it is a dead end on a phone (ADR-0039);
  - it is English only, which breaks the Translatable UI String rule;
  - it forks the response shape from the success path.
- **No Locale parameter yet.** Publishing a non-source Locale is approval, which has its own gate
  (ADR-0039) and enqueues nothing. Adding the parameter now would invite a half-built approval path.
  The translation review spec adds it.

## The client settles the Working Copy before any form leaves the editor

Removing the re-posted body opens a gap: anything typed in the last ~2s exists only in the browser,
and the `pagehide` flush races the navigation. So every form on an editor page first **settles**
the Working Copy before it submits:

- **Publish, hero upload, Goal and Open** flush the pending save and await it. They refuse to submit
  if the editor is frozen or the save hits a real conflict. Then they write the current rev into the
  form.
- **Discard** abandons pending edits instead, so nothing writes them back after the reset.

Deleting the hook outright was rejected: it would lose the Admin's last words, and the rev in the
page goes stale after the first autosave, so it would produce false conflicts.

## Other consequences

- **Discard never lowers the rev.** The reset sets the Working Copy's rev to one above the larger of
  the working and published revs (#219), so an editor still open on the discarded content gets a
  409. Discard and minting a Version also stamp who saved and when (#221).
- **A hero image upload changes only the hero image.** It no longer re-saves the body, which had
  collapsed the Article into one Rich Text Block, even when the upload was refused. It is not
  audited: like Autosave, it is Working Copy state, and Publish audits its promotion.
- **The form save and form create paths are deleted**, along with the "Save draft" button. Autosave
  creates the Article, and the new-Article page enables its Publish and hero forms once the first
  save returns an id. `article_saved` leaves the Audit Log vocabulary.
- **The "Up to date" button comes alive** after the first autosave that follows a change, since the
  page cannot otherwise learn that it became dirty.
- **Petition Publish now redirects**, so the editor reloads with the new Version's rev. This removes
  the false conflict on the first autosave after publishing (#223).
