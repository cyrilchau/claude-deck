CREATE TABLE cards (
  key TEXT PRIMARY KEY,
  summary TEXT, status TEXT, status_category TEXT, issue_type TEXT, project TEXT,
  url TEXT, updated_at TEXT,
  account_id TEXT, workspace_id TEXT,
  base_branch TEXT, branch TEXT,
  repos TEXT,
  extra_info TEXT,
  card_dir TEXT,
  created_at TEXT, modified_at TEXT
);

CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  card_key TEXT REFERENCES cards(key),
  tmux_name TEXT, account_id TEXT, workspace_id TEXT, cwd TEXT,
  status TEXT,
  status_detail TEXT,
  started_at TEXT, last_event_at TEXT, ended_at TEXT,
  resumed_from TEXT
);
CREATE INDEX sessions_card_key ON sessions(card_key);

CREATE TABLE prompts (
  id INTEGER PRIMARY KEY,
  card_key TEXT, session_id TEXT, prompt TEXT, command TEXT, created_at TEXT
);

CREATE TABLE knowledge (
  id INTEGER PRIMARY KEY,
  card_key TEXT, kind TEXT,
  label TEXT, path_or_url TEXT, created_at TEXT
);
CREATE INDEX knowledge_card_key ON knowledge(card_key);

CREATE TABLE hook_events (
  id INTEGER PRIMARY KEY,
  session_id TEXT, event TEXT, payload TEXT, received_at TEXT
);
