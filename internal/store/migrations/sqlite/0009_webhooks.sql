-- Webhooks. hook_tokens are the tokens POST /hooks/<token> starts runs with, kept only as a
-- SHA-256 hash, with the Gorunfiles and servers each may run; hook_calls is every call a token
-- made; webhooks are the URLs gorun posts to when runs start, fail, finish or change something.
CREATE TABLE IF NOT EXISTS hook_tokens (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL,
	prefix TEXT NOT NULL,
	gorunfiles TEXT NOT NULL,
	servers TEXT NOT NULL,
	target TEXT NOT NULL,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS hook_tokens_hash ON hook_tokens (token_hash);

CREATE TABLE IF NOT EXISTS hook_calls (
	id TEXT PRIMARY KEY,
	token_id TEXT NOT NULL,
	token_name TEXT NOT NULL,
	called_at TEXT NOT NULL,
	client TEXT NOT NULL,
	status INTEGER NOT NULL,
	run_id TEXT NOT NULL,
	message TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS hook_calls_called_at ON hook_calls (called_at);

CREATE TABLE IF NOT EXISTS webhooks (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	url TEXT NOT NULL,
	format TEXT NOT NULL,
	events TEXT NOT NULL,
	secret TEXT NOT NULL,
	base_url TEXT NOT NULL,
	created_by TEXT NOT NULL,
	created_at TEXT NOT NULL,
	last_at TEXT NOT NULL,
	last_status INTEGER NOT NULL,
	last_error TEXT NOT NULL
);
