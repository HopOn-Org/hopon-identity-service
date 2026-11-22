ALTER TABLE users
    ADD COLUMN profile_photo_url TEXT,
    ADD COLUMN profile_photo_storage_key TEXT,
    ADD CONSTRAINT users_profile_photo_pair CHECK (
        (profile_photo_url IS NULL) = (profile_photo_storage_key IS NULL)
    );
