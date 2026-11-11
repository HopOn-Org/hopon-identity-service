package domain

import "time"

type DriverDocumentType string

const (
	DriverDocumentLicense      DriverDocumentType = "DRIVING_LICENSE"
	DriverDocumentNationalID   DriverDocumentType = "NATIONAL_ID"
	DriverDocumentProfilePhoto DriverDocumentType = "PROFILE_PHOTO"
	DriverDocumentOther        DriverDocumentType = "OTHER"
)

type DriverDocument struct {
	ID                 string
	DriverID           string
	DocumentType       DriverDocumentType
	StorageKey         string
	VerificationStatus VerificationStatus
	ExpiresAt          *time.Time
	ReviewedBy         *string
	ReviewedAt         *time.Time
	RejectionReason    *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (d DriverDocument) IsApproved() bool {
	return d.VerificationStatus == VerificationApproved
}
