package domain

import "time"

type DriverProfile struct {
	ID                 string
	UserID             string
	LicenseNumber      *string
	LicenseExpiry      *time.Time
	VerificationStatus VerificationStatus
	ReviewedBy         *string
	ReviewedAt         *time.Time
	RejectionReason    *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
	SubmittedAt        *time.Time
}

func (d DriverProfile) IsApproved() bool {
	return d.VerificationStatus == VerificationApproved
}

func (d DriverProfile) HasValidLicense(now time.Time) bool {
	if d.LicenseNumber == nil || d.LicenseExpiry == nil {
		return false
	}

	year, month, day := now.Date()
	expiryYear, expiryMonth, expiryDay := d.LicenseExpiry.Date()

	if expiryYear != year {
		return expiryYear > year
	}
	if expiryMonth != month {
		return expiryMonth > month
	}

	return expiryDay >= day
}
