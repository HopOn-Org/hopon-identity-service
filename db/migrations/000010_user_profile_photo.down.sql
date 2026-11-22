ALTER TABLE users
    DROP CONSTRAINT users_profile_photo_pair,
    DROP COLUMN profile_photo_storage_key,
    DROP COLUMN profile_photo_url;
