-- Service accounts: a membership whose sign_in is 'service' never signs in (no password, no OIDC, no sessions);
-- it uses API tokens only, which the organization's administrators create and revoke (/users/{id}/tokens). For
-- automation such as CI, in organizations that otherwise sign in with Google only.
ALTER TABLE users DROP CONSTRAINT users_sign_in_check;
ALTER TABLE users ADD CONSTRAINT users_sign_in_check CHECK (sign_in IN ('both', 'password', 'oidc', 'service'));
