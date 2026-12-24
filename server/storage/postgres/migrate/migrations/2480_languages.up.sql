-- Emails in the reader's language (server/languages). An organization's default language, for the members who chose
-- none and for addresses that are no member's: one row per organization that has one; no row is English. The
-- application changes it (PUT /organization/language); deleting the organization deletes it.
CREATE TABLE organization_languages (
    tenant_id  text        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    language   text        NOT NULL CHECK (language ~ '^[a-z]{2,3}(-[A-Z]{2})?$' AND language <> 'en'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL DEFAULT '' CHECK (length(updated_by) <= 255)
);
SELECT rport_enable_rls('organization_languages');

-- The language of a signup, for its emails before there is an account ('' : none, English). Nodes of the previous
-- release name their columns and leave it ''.
ALTER TABLE signups ADD COLUMN language text NOT NULL DEFAULT '' CHECK (length(language) <= 16);
