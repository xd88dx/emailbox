-- NOTE: keep this file ASCII-only. sqlc miscomputes query boundaries when a
-- .sql file contains multi-byte characters and silently truncates the SQL.
-- Explanations live in pkg/repo/api_keys.go instead.

-- name: GetAPIKeyByTenant :one
SELECT * FROM tenant_api_keys WHERE tenant_id = $1 LIMIT 1;

-- name: GetAPIKeyByHash :one
SELECT tenant_api_keys.* FROM tenant_api_keys
JOIN tenants ON tenants.id = tenant_api_keys.tenant_id AND tenants.deleted_at IS NULL
JOIN users ON users.id = tenants.created_by AND users.deleted_at IS NULL AND users.status = 'active'
WHERE tenant_api_keys.token_hash = $1 LIMIT 1;

-- name: UpsertAPIKey :exec
INSERT INTO tenant_api_keys (tenant_id, token_hash, token_enc)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_id) DO UPDATE
SET token_hash = EXCLUDED.token_hash,
    token_enc = EXCLUDED.token_enc,
    updated_at = CURRENT_TIMESTAMP;
