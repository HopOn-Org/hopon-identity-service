package domain

import "time"

type VehicleDocumentType string

const (
	VehicleDocumentRegistration VehicleDocumentType = "REGISTRATION_CERTIFICATE"
	VehicleDocumentInsurance    VehicleDocumentType = "INSURANCE_CERTIFICATE"
	VehicleDocumentPermit       VehicleDocumentType = "PERMIT"
	VehicleDocumentOther        VehicleDocumentType = "OTHER"
)

type VehicleDocument struct {
	ID                 string
	VehicleID          string
	DocumentType       VehicleDocumentType
	StorageKey         string
	VerificationStatus VerificationStatus
	ExpiresAt          *time.Time
	ReviewedBy         *string
	ReviewedAt         *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	RejectionReason    *string
}

func (d VehicleDocument) IsApproved() bool {
	return d.VerificationStatus == VerificationApproved
}
