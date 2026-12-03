-- Behaviour Diff fixture: applied after migrate + seed + create-dummy-admin.
-- Dates are fixed so output is stable. Document ids are fixed literals.
PRAGMA foreign_keys = OFF;

-- Fallback Chain: x-default follows the chain, not the default locale.
INSERT INTO settings (key, value) VALUES ('fallback_chain', 'fr,de,en')
  ON CONFLICT(key) DO UPDATE SET value = excluded.value;

-- Petition: a plain de Published Copy on the current Petition Version.
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
VALUES ('petition_version', 1, 'published', 'de',
  '{"schema":1,"blocks":[{"id":"bd-pet-1","type":"rich_text","html":"<p>Wir, die Unterzeichnenden, fordern unsere Fuehrung zum Handeln auf.</p>"}]}',
  1, '2026-01-01 10:00:00+00:00');

-- Article 1: en source with de + fr Published Copies; carries the upload.
INSERT INTO articles (id, title, slug, image_path, status, created_at, published_at, published_image_path, last_published_at, source_locale)
VALUES (1, 'Alpha', 'alpha', '/uploads/c414cd0e204de974f73753c7e28d7638e7b3691bb8b1a2bab6b25bb7fed7ce77.png', 'published',
  '2026-01-02 10:00:00+00:00', '2026-01-02 10:00:00+00:00',
  '/uploads/c414cd0e204de974f73753c7e28d7638e7b3691bb8b1a2bab6b25bb7fed7ce77.png', '2026-01-02 10:00:00+00:00', 'en');
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES
 ('article', 1, 'working',   'en', '{"schema":1,"title":"Alpha","blocks":[{"id":"bd-a1","type":"rich_text","html":"<p>Alpha body.</p>"}]}', 1, '2026-01-02 10:00:00+00:00'),
 ('article', 1, 'published', 'en', '{"schema":1,"title":"Alpha","blocks":[{"id":"bd-a1","type":"rich_text","html":"<p>Alpha body.</p>"}]}', 1, '2026-01-02 10:00:00+00:00'),
 ('article', 1, 'published', 'de', '{"schema":1,"title":"Alpha DE","blocks":[{"id":"bd-a1","type":"rich_text","html":"<p>Alpha Text.</p>"}]}', 1, '2026-01-02 10:00:00+00:00'),
 ('article', 1, 'published', 'fr', '{"schema":1,"title":"Alpha FR","blocks":[{"id":"bd-a1","type":"rich_text","html":"<p>Texte alpha.</p>"}]}', 1, '2026-01-02 10:00:00+00:00');

-- Article 2: de-sourced, published in de + fr.
INSERT INTO articles (id, title, slug, status, created_at, published_at, last_published_at, source_locale)
VALUES (2, 'Beta', 'beta', 'published', '2026-01-03 10:00:00+00:00', '2026-01-03 10:00:00+00:00', '2026-01-03 10:00:00+00:00', 'de');
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES
 ('article', 2, 'working',   'de', '{"schema":1,"title":"Beta DE","blocks":[{"id":"bd-b1","type":"rich_text","html":"<p>Beta Text.</p>"}]}', 1, '2026-01-03 10:00:00+00:00'),
 ('article', 2, 'published', 'de', '{"schema":1,"title":"Beta DE","blocks":[{"id":"bd-b1","type":"rich_text","html":"<p>Beta Text.</p>"}]}', 1, '2026-01-03 10:00:00+00:00'),
 ('article', 2, 'published', 'fr', '{"schema":1,"title":"Beta FR","blocks":[{"id":"bd-b1","type":"rich_text","html":"<p>Texte beta.</p>"}]}', 1, '2026-01-03 10:00:00+00:00');

-- Article 3: en source edited after its de copy was translated, so the de
-- copy is Stale (its sidecar hashes no longer match the source).
INSERT INTO articles (id, title, slug, status, created_at, published_at, last_published_at, source_locale)
VALUES (3, 'Gamma', 'gamma', 'published', '2026-01-04 10:00:00+00:00', '2026-01-04 10:00:00+00:00', '2026-01-04 10:00:00+00:00', 'en');
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES
 ('article', 3, 'working',   'en', '{"schema":1,"title":"Gamma","blocks":[{"id":"bd-g1","type":"rich_text","html":"<p>Gamma, edited later.</p>"}]}', 1, '2026-01-04 10:00:00+00:00'),
 ('article', 3, 'published', 'en', '{"schema":1,"title":"Gamma","blocks":[{"id":"bd-g1","type":"rich_text","html":"<p>Gamma, edited later.</p>"}]}', 1, '2026-01-04 10:00:00+00:00'),
 ('article', 3, 'published', 'de', '{"schema":1,"title":"Gamma DE","blocks":[{"id":"bd-g1","type":"rich_text","html":"<p>Gamma alt.</p>"}],"translation":{"$.title":{"source_hash":"stale-hash-0","provenance":"machine"},"<bd-g1>.html":{"source_hash":"stale-hash-1","provenance":"machine"}}}', 1, '2026-01-04 10:00:00+00:00');

-- Article 4: one Published Copy in an unregistered Locale (pl).
INSERT INTO articles (id, title, slug, status, created_at, published_at, last_published_at, source_locale)
VALUES (4, 'Delta', 'delta', 'published', '2026-01-05 10:00:00+00:00', '2026-01-05 10:00:00+00:00', '2026-01-05 10:00:00+00:00', 'en');
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES
 ('article', 4, 'working',   'en', '{"schema":1,"title":"Delta","blocks":[{"id":"bd-d1","type":"rich_text","html":"<p>Delta body.</p>"}]}', 1, '2026-01-05 10:00:00+00:00'),
 ('article', 4, 'published', 'en', '{"schema":1,"title":"Delta","blocks":[{"id":"bd-d1","type":"rich_text","html":"<p>Delta body.</p>"}]}', 1, '2026-01-05 10:00:00+00:00'),
 ('article', 4, 'published', 'pl', '{"schema":1,"title":"Delta PL","blocks":[{"id":"bd-d1","type":"rich_text","html":"<p>Tresc delta.</p>"}]}', 1, '2026-01-05 10:00:00+00:00');

-- A draft Article, so admin lists show more than published rows.
INSERT INTO articles (id, title, slug, status, created_at, source_locale)
VALUES (5, 'Epsilon draft', NULL, 'draft', '2026-01-06 10:00:00+00:00', 'en');
INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
VALUES ('article', 5, 'working', 'en', '{"schema":1,"title":"Epsilon draft","blocks":[{"id":"bd-e1","type":"rich_text","html":"<p>Draft.</p>"}]}', 1, '2026-01-06 10:00:00+00:00');

-- Signatures: one confirmed+published, one pending.
INSERT INTO signatures (id, petition_id, petition_version_id, name, email, country, profession, comment, publish_consent, published, status, verification_method, created_at) VALUES
 (1, 1, 1, 'Ada Example', 'ada@example.test', 'DE', 'Engineer', 'Gern.', 1, 1, 'confirmed', 'email', '2026-01-07 10:00:00+00:00'),
 (2, 1, 1, 'Bo Pending', 'bo@example.test', 'FR', '', '', 0, 0, 'pending', 'email', '2026-01-08 10:00:00+00:00');
UPDATE petitions SET confirmed_count = 1 WHERE id = 1;
