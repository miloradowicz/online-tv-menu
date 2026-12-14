-- name: CreateFranchise :one
-- A new franchise: active, revision 1.
INSERT INTO franchises (id, name, name_key, description)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetFranchise :one
SELECT * FROM franchises WHERE id = $1;

-- name: LockFranchise :one
-- The franchise, locked until the transaction ends, for a check that depends on it (SPEC §14.3).
SELECT * FROM franchises WHERE id = $1 FOR UPDATE;

-- name: ListFranchises :many
-- A page of franchises with their store counts: archived ones only if asked, names matching pattern
-- (a LIKE pattern on name_key), by name in ICU's root collation, the id breaking ties.
SELECT sqlc.embed(f), c.active_stores, c.archived_stores
FROM franchises f
CROSS JOIN LATERAL (
    SELECT count(*) FILTER (WHERE s.status = 'active')   AS active_stores,
           count(*) FILTER (WHERE s.status = 'archived') AS archived_stores
    FROM stores s WHERE s.franchise_id = f.id
) c
WHERE (sqlc.arg(include_archived)::boolean OR f.status = 'active')
  AND f.name_key LIKE sqlc.arg(pattern)::text
ORDER BY
    CASE WHEN sqlc.arg(descending)::boolean THEN NULL ELSE f.name END COLLATE "und-x-icu" ASC,
    CASE WHEN sqlc.arg(descending)::boolean THEN f.name END COLLATE "und-x-icu" DESC,
    f.id
LIMIT sqlc.arg(page_size)::integer OFFSET sqlc.arg(skip)::integer;

-- name: CountFranchises :one
-- How many franchises ListFranchises finds on all its pages.
SELECT count(*) FROM franchises
WHERE (sqlc.arg(include_archived)::boolean OR status = 'active')
  AND name_key LIKE sqlc.arg(pattern)::text;

-- name: StoreCounts :one
-- A franchise's stores, active and archived.
SELECT count(*) FILTER (WHERE status = 'active')   AS active,
       count(*) FILTER (WHERE status = 'archived') AS archived
FROM stores WHERE franchise_id = $1;

-- name: FranchiseByNameKey :one
-- The franchise holding a name, for name.taken.
SELECT id, name FROM franchises WHERE name_key = $1;

-- name: UpdateFranchise :one
-- Writes a locked franchise's fields; its revision grows by one.
UPDATE franchises
SET name = $2, name_key = $3, description = $4, status = $5, revision = revision + 1
WHERE id = $1
RETURNING *;

-- name: LockFranchiseStores :many
-- A locked franchise's stores, locked in turn: parent before children (SPEC §14.3).
SELECT * FROM stores WHERE franchise_id = $1 ORDER BY id FOR UPDATE;

-- name: DeleteFranchise :exec
DELETE FROM franchises WHERE id = $1;

-- name: CreateStore :one
-- A new store: active, revision 1.
INSERT INTO stores (id, franchise_id, name, name_key, description)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetStore :one
SELECT * FROM stores WHERE id = $1;

-- name: LockStore :one
-- The store, locked until the transaction ends, for a check that depends on it (SPEC §14.3).
SELECT * FROM stores WHERE id = $1 FOR UPDATE;

-- name: DeleteStore :exec
DELETE FROM stores WHERE id = $1;
