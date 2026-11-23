DROP INDEX driver_profiles_review_queue;
DROP INDEX vehicle_documents_type_unique;
DROP INDEX driver_documents_type_unique;
ALTER TABLE vehicle_documents DROP COLUMN rejection_reason;
ALTER TABLE vehicles DROP COLUMN rejection_reason,DROP COLUMN reviewed_at,DROP COLUMN reviewed_by;
ALTER TABLE driver_profiles DROP COLUMN submitted_at;
-- Driver challenges/proofs must be removed deliberately before reverting the
-- client/purpose constraints. Fail rather than silently deleting auth evidence.
ALTER TABLE auth_registration_proofs DROP CONSTRAINT auth_registration_proofs_client_id_check;
ALTER TABLE auth_registration_proofs ADD CONSTRAINT auth_registration_proofs_client_id_check CHECK(client_id='hopon-passenger-app');
ALTER TABLE user_phone_verifications DROP CONSTRAINT user_phone_verifications_purpose_check;
ALTER TABLE user_phone_verifications ADD CONSTRAINT user_phone_verifications_purpose_check CHECK(purpose IN ('REGISTRATION','PHONE_CHANGE','PHONE_VERIFICATION'));
