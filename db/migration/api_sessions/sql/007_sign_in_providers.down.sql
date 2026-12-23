ALTER TABLE oidc_identities DROP COLUMN issuer_group;
ALTER TABLE cli_logins DROP COLUMN auth_provider;
ALTER TABLE oidc_tickets DROP COLUMN provider;
ALTER TABLE oidc_logins DROP COLUMN provider;
