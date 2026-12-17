-- Webhooks. hook_tokens are the tokens POST /hooks/<token> starts runs with, kept only as a
-- SHA-256 hash, with the Gorunfiles and servers each may run; hook_calls is every call a token
-- made; webhooks are the URLs gorun posts to when runs start, fail, finish or change something.
CREATE TABLE IF NOT EXISTS hook_tokens (
	id VARCHAR(32) NOT NULL PRIMARY KEY,
	name VARCHAR(64) NOT NULL,
	token_hash VARCHAR(64) NOT NULL,
	prefix VARCHAR(16) NOT NULL,
	gorunfiles TEXT NOT NULL,
	servers TEXT NOT NULL,
	target VARCHAR(255) NOT NULL,
	created_by VARCHAR(255) NOT NULL,
	created_at VARCHAR(64) NOT NULL,
	last_used_at VARCHAR(64) NOT NULL,
	UNIQUE KEY hook_tokens_hash (token_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS hook_calls (
	id VARCHAR(32) NOT NULL PRIMARY KEY,
	token_id VARCHAR(32) NOT NULL,
	token_name VARCHAR(64) NOT NULL,
	called_at VARCHAR(64) NOT NULL,
	client VARCHAR(255) NOT NULL,
	status INTEGER NOT NULL,
	run_id VARCHAR(255) NOT NULL,
	message TEXT NOT NULL,
	KEY hook_calls_called_at (called_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS webhooks (
	id VARCHAR(32) NOT NULL PRIMARY KEY,
	name VARCHAR(64) NOT NULL,
	url TEXT NOT NULL,
	format VARCHAR(16) NOT NULL,
	events VARCHAR(255) NOT NULL,
	secret VARCHAR(255) NOT NULL,
	base_url VARCHAR(512) NOT NULL,
	created_by VARCHAR(255) NOT NULL,
	created_at VARCHAR(64) NOT NULL,
	last_at VARCHAR(64) NOT NULL,
	last_status INTEGER NOT NULL,
	last_error TEXT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
