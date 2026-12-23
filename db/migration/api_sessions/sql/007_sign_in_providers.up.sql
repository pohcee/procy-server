-- Several sign-in providers ([[oidc.providers]]; Postgres keeps the same in migration 2200). provider: the id of the
-- provider a pending sign-in, a sign-in code or a CLI approval went through ('' = the first provider, as written
-- by an earlier release). issuer_group: the group of a pinned identity (the provider's configured issuer; '' = the
-- issuer itself, as pinned by an earlier release); a login has at most one identity per group.
ALTER TABLE oidc_logins ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_tickets ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE cli_logins ADD COLUMN auth_provider TEXT NOT NULL DEFAULT '';
ALTER TABLE oidc_identities ADD COLUMN issuer_group TEXT NOT NULL DEFAULT '';
