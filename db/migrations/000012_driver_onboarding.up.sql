ALTER TABLE user_phone_verifications DROP CONSTRAINT user_phone_verifications_purpose_check;
ALTER TABLE user_phone_verifications ADD CONSTRAINT user_phone_verifications_purpose_check
 CHECK (purpose IN ('REGISTRATION','DRIVER_REGISTRATION','PHONE_CHANGE','PHONE_VERIFICATION'));
ALTER TABLE auth_registration_proofs DROP CONSTRAINT auth_registration_proofs_client_id_check;
ALTER TABLE auth_registration_proofs ADD CONSTRAINT auth_registration_proofs_client_id_check
 CHECK (client_id IN ('hopon-passenger-app','hopon-driver-app'));
ALTER TABLE driver_profiles ADD COLUMN submitted_at TIMESTAMPTZ;
ALTER TABLE vehicles
 ADD COLUMN reviewed_by UUID REFERENCES users(id),
 ADD COLUMN reviewed_at TIMESTAMPTZ,
 ADD COLUMN rejection_reason TEXT;
ALTER TABLE vehicle_documents ADD COLUMN rejection_reason TEXT;
CREATE UNIQUE INDEX driver_documents_type_unique ON driver_documents(driver_id,document_type);
CREATE UNIQUE INDEX vehicle_documents_type_unique ON vehicle_documents(vehicle_id,document_type);
CREATE INDEX driver_profiles_review_queue ON driver_profiles(verification_status,submitted_at)
 WHERE submitted_at IS NOT NULL;
