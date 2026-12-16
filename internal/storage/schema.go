// Does:  Holds the SQL of the base schema and of each schema step that follows it.
// Holds: Every step only adds columns, tables and indexes, so a binary from before a step still opens the result.

package storage

const schemaSQL = `
CREATE TABLE IF NOT EXISTS hits (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    domain         TEXT    NOT NULL UNIQUE,
    score          INTEGER NOT NULL,
    severity       TEXT    NOT NULL,
    keywords       TEXT    NOT NULL DEFAULT '[]',
    issuer         TEXT    DEFAULT '',
    issuer_cn      TEXT    DEFAULT '',
    san_domains    TEXT    DEFAULT '[]',
    cert_not_before DATETIME,
    ct_log         TEXT    DEFAULT '',
    profile        TEXT    DEFAULT '',
    session        TEXT    DEFAULT '',
    created_at     DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at     DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_hits_score      ON hits (score DESC);
CREATE INDEX IF NOT EXISTS idx_hits_domain     ON hits (domain);
CREATE INDEX IF NOT EXISTS idx_hits_session    ON hits (session);
CREATE INDEX IF NOT EXISTS idx_hits_created_at ON hits (created_at);
CREATE INDEX IF NOT EXISTS idx_hits_severity   ON hits (severity);
`

const migrationV2SQL = `
ALTER TABLE hits ADD COLUMN is_live INTEGER DEFAULT 0;
ALTER TABLE hits ADD COLUMN resolved_ips TEXT DEFAULT '[]';
ALTER TABLE hits ADD COLUMN hosting_provider TEXT DEFAULT '';
ALTER TABLE hits ADD COLUMN http_status INTEGER DEFAULT 0;
ALTER TABLE hits ADD COLUMN live_checked_at DATETIME;
ALTER TABLE hits ADD COLUMN bookmarked INTEGER DEFAULT 0;
`

const migrationV2IndexSQL = `
CREATE INDEX IF NOT EXISTS idx_hits_bookmarked ON hits (bookmarked) WHERE bookmarked = 1;
CREATE INDEX IF NOT EXISTS idx_hits_is_live    ON hits (is_live);
`

const migrationV3SQL = `
ALTER TABLE hits ADD COLUMN base_domain TEXT DEFAULT '';
`

const migrationV3IndexSQL = `
CREATE INDEX IF NOT EXISTS idx_hits_base_domain ON hits (base_domain);
`

const migrationV4SQL = `
ALTER TABLE hits ADD COLUMN signals TEXT DEFAULT '[]';
ALTER TABLE hits ADD COLUMN category TEXT DEFAULT '';
`

const migrationV4IndexSQL = `
CREATE INDEX IF NOT EXISTS idx_hits_category ON hits (category);
`

// Why: user_version is the step counter; steps 2 to 4 predate it and run on every open instead.
const schemaVersion = 7

const migrationV5SQL = `
ALTER TABLE hits ADD COLUMN campaign_id INTEGER;
ALTER TABLE hits ADD COLUMN cert_not_after DATETIME;
ALTER TABLE hits ADD COLUMN logged_at DATETIME;
ALTER TABLE hits ADD COLUMN page_title TEXT DEFAULT '';
ALTER TABLE hits ADD COLUMN favicon_sha256 TEXT DEFAULT '';

CREATE TABLE campaigns (
    id         INTEGER  PRIMARY KEY AUTOINCREMENT,
    key        TEXT     NOT NULL,
    issuer     TEXT     NOT NULL,
    suffix     TEXT     NOT NULL,
    shape      TEXT     NOT NULL,
    live_since DATETIME,
    created_at DATETIME NOT NULL
);

CREATE TABLE log_cursors (
    log_key    TEXT     PRIMARY KEY,
    name       TEXT     NOT NULL,
    kind       TEXT     NOT NULL,
    next_index INTEGER  NOT NULL,
    tree_size  INTEGER  NOT NULL,
    skipped    INTEGER  NOT NULL DEFAULT 0,
    status     TEXT     NOT NULL DEFAULT '',
    updated_at DATETIME NOT NULL
);

CREATE INDEX idx_hits_campaign ON hits (campaign_id) WHERE campaign_id IS NOT NULL;
`

const migrationV6SQL = `
CREATE TABLE hit_facts (
    kind    TEXT    NOT NULL,
    value   TEXT    NOT NULL,
    hit_id  INTEGER NOT NULL,
    seen_at INTEGER NOT NULL,
    PRIMARY KEY (kind, value, hit_id)
) WITHOUT ROWID;

CREATE INDEX idx_hit_facts_hit ON hit_facts (hit_id, kind);

CREATE TRIGGER trg_hits_delete_facts AFTER DELETE ON hits
BEGIN
    DELETE FROM hit_facts WHERE hit_id = OLD.id;
END;

CREATE TABLE patterns (
    id             INTEGER  PRIMARY KEY AUTOINCREMENT,
    campaign_id    INTEGER  NOT NULL UNIQUE,
    spec           TEXT     NOT NULL,
    status         TEXT     NOT NULL,
    reason         TEXT     NOT NULL DEFAULT '',
    trained        INTEGER  NOT NULL,
    sample         INTEGER  NOT NULL,
    sample_matches INTEGER  NOT NULL,
    created_at     DATETIME NOT NULL,
    retired_at     DATETIME
);

ALTER TABLE hits ADD COLUMN held_signals TEXT NOT NULL DEFAULT '[]';
ALTER TABLE hits ADD COLUMN held_points INTEGER NOT NULL DEFAULT 0;
`

const migrationV7SQL = `
ALTER TABLE hits ADD COLUMN last_live_at DATETIME;

CREATE TABLE pages (
    hit_id          INTEGER  NOT NULL,
    identity        TEXT     NOT NULL,
    fetched_at      DATETIME NOT NULL,
    status          INTEGER  NOT NULL,
    final_host      TEXT     NOT NULL DEFAULT '',
    title           TEXT     NOT NULL DEFAULT '',
    password_fields INTEGER  NOT NULL DEFAULT 0,
    sha256          TEXT     NOT NULL,
    size            INTEGER  NOT NULL,
    truncated       INTEGER  NOT NULL DEFAULT 0,
    facts_dropped   INTEGER  NOT NULL DEFAULT 0,
    cloak           TEXT     NOT NULL DEFAULT '',
    PRIMARY KEY (hit_id, identity)
) WITHOUT ROWID;

CREATE INDEX idx_pages_fetched ON pages (fetched_at);
CREATE INDEX idx_pages_cloak ON pages (hit_id) WHERE cloak NOT IN ('', 'same');

CREATE TRIGGER trg_hits_delete_pages AFTER DELETE ON hits
BEGIN
    DELETE FROM pages WHERE hit_id = OLD.id;
END;
`

// Does:  Lists the numbered schema steps in order; each runs once, inside the transaction that sets its version.
var schemaSteps = []struct {
	version int
	sql     string
}{
	{5, migrationV5SQL},
	{6, migrationV6SQL},
	{7, migrationV7SQL},
}
