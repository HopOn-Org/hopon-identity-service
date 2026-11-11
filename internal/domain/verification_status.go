package domain

type VerificationStatus string

const (
	VerificationPending   VerificationStatus = "PENDING"
	VerificationApproved  VerificationStatus = "APPROVED"
	VerificationRejected  VerificationStatus = "REJECTED"
	VerificationSuspended VerificationStatus = "SUSPENDED"
	VerificationExpired   VerificationStatus = "EXPIRED"
)

func (s VerificationStatus) IsValid() bool {
	switch s {
	case VerificationPending,
		VerificationApproved,
		VerificationRejected,
		VerificationSuspended,
		VerificationExpired:
		return true
	default:
		return false
	}
}
