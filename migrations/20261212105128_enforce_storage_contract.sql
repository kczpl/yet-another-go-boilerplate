-- A default does not check an explicit id. A UUID with another variant
-- can give a NULL version. IS TRUE rejects that value too.
ALTER TABLE users
    ADD CONSTRAINT users_id_v7 CHECK ((uuid_extract_version(id) = 7) IS TRUE),
    ADD CONSTRAINT users_email_bytes CHECK (octet_length(email) <= 254),
    ADD CONSTRAINT users_name_present CHECK (btrim(name, E' \t\n\r\f\x0b') <> ''),
    ADD CONSTRAINT users_hash_present CHECK (password_hash <> ''),
    ADD CONSTRAINT users_times_finite CHECK (isfinite(created_at) AND isfinite(updated_at));

ALTER TABLE notes
    ADD CONSTRAINT notes_id_v7 CHECK ((uuid_extract_version(id) = 7) IS TRUE),
    ADD CONSTRAINT notes_text_present CHECK (btrim(text, E' \t\n\r\f\x0b') <> ''),
    ADD CONSTRAINT notes_times_finite CHECK (isfinite(created_at) AND isfinite(updated_at));

ALTER TABLE sessions
    ADD CONSTRAINT sessions_token_hash_hex CHECK (token_hash ~ '^[0-9a-f]{64}$'),
    ADD CONSTRAINT sessions_times_finite CHECK (isfinite(created_at) AND isfinite(expires_at));
