-- A watch is one thing being followed: a work, a game, a character. Its
-- sources say where announcements for it are published.
CREATE TABLE IF NOT EXISTS watches (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  name_zh    TEXT NOT NULL DEFAULT '',
  keywords   TEXT NOT NULL DEFAULT '[]', -- JSON array of strings
  sources    TEXT NOT NULL DEFAULT '[]', -- JSON array of {type, url, keyword}
  created_at INTEGER NOT NULL,
  characters TEXT NOT NULL DEFAULT '[]', -- JSON array of {id, nameZh, names, voice}
  characters_only INTEGER NOT NULL DEFAULT 0 -- 1: only what names one of them
);

-- A theme is one announcement: a collab, a pop-up shop, a prize line-up, the
-- theatre goods. Goods are published in batches, so the theme is the unit the
-- front page lists.
CREATE TABLE IF NOT EXISTS themes (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  watch_id   TEXT NOT NULL REFERENCES watches(id) ON DELETE CASCADE,
  key        TEXT NOT NULL,              -- URL of the primary source
  title      TEXT NOT NULL,
  kind       TEXT NOT NULL DEFAULT 'goods',
  announced  TEXT NOT NULL DEFAULT '',   -- YYYY-MM-DD
  period     TEXT NOT NULL DEFAULT '',
  venue      TEXT NOT NULL DEFAULT '',
  summary    TEXT NOT NULL DEFAULT '',
  cover      TEXT NOT NULL DEFAULT '',   -- local image file name
  gallery    TEXT NOT NULL DEFAULT '[]', -- JSON array of local image file names
  sources    TEXT NOT NULL DEFAULT '[]', -- JSON array of {label, url}
  first_seen INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  characters TEXT NOT NULL DEFAULT '[]'  -- JSON array of the IDs of characters it names
);
CREATE INDEX IF NOT EXISTS idx_themes_watch ON themes(watch_id);
-- One announcement may concern several watches (a crossover lottery), so a
-- key is unique per watch, not globally.
CREATE UNIQUE INDEX IF NOT EXISTS idx_themes_watch_key ON themes(watch_id, key);

CREATE TABLE IF NOT EXISTS items (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  theme_id INTEGER NOT NULL REFERENCES themes(id) ON DELETE CASCADE,
  pos      INTEGER NOT NULL,
  name     TEXT NOT NULL,
  name_zh  TEXT NOT NULL DEFAULT '',
  price    TEXT NOT NULL DEFAULT '',
  variants TEXT NOT NULL DEFAULT '',
  spec     TEXT NOT NULL DEFAULT '',
  images   TEXT NOT NULL DEFAULT '[]',  -- JSON array of local image file names
  src      TEXT NOT NULL DEFAULT ''     -- product page, when the source has one
);
CREATE INDEX IF NOT EXISTS idx_items_theme ON items(theme_id);

-- What was marked as a favorite: a theme, or one item of it by name. Items are
-- rewritten on every refresh and may be renamed, so a copy is kept in data.
CREATE TABLE IF NOT EXISTS favorites (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  theme_id   INTEGER NOT NULL REFERENCES themes(id) ON DELETE CASCADE,
  item       TEXT NOT NULL DEFAULT '',     -- '' for the theme itself
  data       TEXT NOT NULL DEFAULT 'null', -- JSON of the item when marked
  created_at INTEGER NOT NULL,
  UNIQUE (theme_id, item)
);

-- Themes marked as seen. A theme that gains items is taken out again.
CREATE TABLE IF NOT EXISTS seen (
  theme_id   INTEGER PRIMARY KEY REFERENCES themes(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL
);

-- An item to be bought or bought, by its name in the theme. As with favorites, a
-- copy of the item is kept in data.
CREATE TABLE IF NOT EXISTS purchases (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  theme_id   INTEGER NOT NULL REFERENCES themes(id) ON DELETE CASCADE,
  item       TEXT NOT NULL,
  state      TEXT NOT NULL,                -- want, ordered or arrived
  yen        INTEGER,                      -- price of one; NULL when not known
  count      INTEGER NOT NULL DEFAULT 1,
  day        TEXT NOT NULL DEFAULT '',     -- YYYY-MM-DD it was ordered; '' while wanted
  data       TEXT NOT NULL,                -- JSON of the item
  created_at INTEGER NOT NULL,
  UNIQUE (theme_id, item)
);

-- Themes whose end was announced ahead, with the last day it was told for: when
-- that day is put off, the new one is told as well.
CREATE TABLE IF NOT EXISTS reminders (
  theme_id INTEGER PRIMARY KEY REFERENCES themes(id) ON DELETE CASCADE,
  ends     TEXT NOT NULL
);

-- Remote image URL -> local file. Announcement pages are taken down once a
-- campaign ends, so every image is kept locally the first time it is seen.
CREATE TABLE IF NOT EXISTS images (
  url  TEXT PRIMARY KEY,
  file TEXT NOT NULL
);

-- Japanese -> Chinese, so a name is translated once. via is 'glossary',
-- 'google' or 'partial' (machine translation failed; retried next run).
CREATE TABLE IF NOT EXISTS translations (
  ja  TEXT PRIMARY KEY,
  zh  TEXT NOT NULL,
  via TEXT NOT NULL
);

-- Article pages already judged. 'skip' pages are not fetched again. A page is
-- 'unnamed' for one watch only, whose ID then stands before the URL: it names
-- none of the characters followed.
CREATE TABLE IF NOT EXISTS pages (
  url        TEXT PRIMARY KEY,
  status     TEXT NOT NULL,
  checked_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);
