package domain

import "errors"

// OperationError adds a fixed, non-sensitive stage while preserving classification.
type OperationError struct {
	Stage string
	Err   error
}

func (e *OperationError) Error() string          { return e.Stage + ": " + e.Err.Error() }
func (e *OperationError) Unwrap() error          { return e.Err }
func (e *OperationError) OperationStage() string { return e.Stage }

func AtStage(stage string, err error) error {
	if err == nil {
		return nil
	}
	return &OperationError{Stage: stage, Err: err}
}

var (
	ErrNotFound                  = errors.New("resource not found")
	ErrAlreadyExists             = errors.New("resource already exists")
	ErrInvalidInput              = errors.New("invalid input")
	ErrUnauthorized              = errors.New("unauthorized")
	ErrForbidden                 = errors.New("forbidden")
	ErrAccountSuspended          = errors.New("account suspended")
	ErrInvalidStatus             = errors.New("invalid status")
	ErrInvalidStateTransition    = errors.New("invalid state transition")
	ErrProvisioningPending       = errors.New("registration pending; retry with the same OTP session and code")
	ErrInvalidRegistrationProof  = errors.New("invalid or expired registration proof")
	ErrRegistrationProofConsumed = errors.New("registration proof already consumed")

	ErrPhoneAlreadyVerified = errors.New("phone number already verified by another account")
	ErrPhoneNotVerified     = errors.New("phone number not verified")
	ErrOTPExpired           = errors.New("verification code expired")
	ErrOTPInvalid           = errors.New("invalid verification code")
	ErrOTPAlreadyUsed       = errors.New("verification code already consumed")
	ErrOTPAttemptsExceeded  = errors.New("verification attempts exceeded")

	ErrDriverNotApproved   = errors.New("driver not approved")
	ErrVehicleNotApproved  = errors.New("vehicle not approved")
	ErrDocumentNotApproved = errors.New("document not approved")
)
