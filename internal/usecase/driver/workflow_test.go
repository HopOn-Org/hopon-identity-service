package driver

import (
	"hopon-identity-service/internal/domain"
	"testing"
	"time"
)

func eligibleTestApplication(now time.Time) Application {
	future := now.AddDate(1, 0, 0)
	number := "LIC123"
	return Application{User: domain.User{Status: domain.UserStatusActive}, Driver: domain.DriverProfile{VerificationStatus: domain.VerificationApproved, SubmittedAt: &now, LicenseNumber: &number, LicenseExpiry: &future}, Documents: []domain.DriverDocument{{DocumentType: domain.DriverDocumentLicense, StorageKey: "licence", ExpiresAt: &future, VerificationStatus: domain.VerificationApproved}, {DocumentType: domain.DriverDocumentNationalID, StorageKey: "national-id", VerificationStatus: domain.VerificationApproved}}, Vehicles: []VehicleApplication{{Vehicle: domain.Vehicle{ID: "vehicle", VerificationStatus: domain.VerificationApproved}, Documents: []domain.VehicleDocument{{DocumentType: domain.VehicleDocumentRegistration, StorageKey: "registration", VerificationStatus: domain.VerificationApproved}, {DocumentType: domain.VehicleDocumentInsurance, StorageKey: "insurance", ExpiresAt: &future, VerificationStatus: domain.VerificationApproved}}}}}
}
func TestDriverEligibilityRequiresAllApprovalsAndValidity(t *testing.T) {
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	past := now.AddDate(0, 0, -1)
	for _, tc := range []struct {
		name     string
		mutate   func(*Application)
		eligible bool
	}{
		{"approved", func(*Application) {}, true},
		{"inactive account", func(a *Application) { a.User.Status = domain.UserStatusSuspended }, false},
		{"pending driver", func(a *Application) { a.Driver.VerificationStatus = domain.VerificationPending }, false},
		{"suspended driver", func(a *Application) { a.Driver.VerificationStatus = domain.VerificationSuspended }, false},
		{"not submitted", func(a *Application) { a.Driver.SubmittedAt = nil }, false},
		{"expired licence", func(a *Application) { a.Driver.LicenseExpiry = &past }, false},
		{"unapproved driver document", func(a *Application) { a.Documents[0].VerificationStatus = domain.VerificationPending }, false},
		{"missing licence expiry evidence", func(a *Application) { a.Documents[0].ExpiresAt = nil }, false},
		{"expired identity document", func(a *Application) { a.Documents[1].ExpiresAt = &past }, false},
		{"unapproved vehicle", func(a *Application) { a.Vehicles[0].Vehicle.VerificationStatus = domain.VerificationRejected }, false},
		{"expired insurance", func(a *Application) { a.Vehicles[0].Documents[1].ExpiresAt = &past }, false},
		{"unapproved insurance", func(a *Application) { a.Vehicles[0].Documents[1].VerificationStatus = domain.VerificationPending }, false},
		{"missing vehicle", func(a *Application) { a.Vehicles = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := eligibleTestApplication(now)
			tc.mutate(&a)
			result := a.Eligibility(now, "")
			if result.CanAcceptRides != tc.eligible {
				t.Fatalf("unexpected eligibility: %+v", result)
			}
			if !tc.eligible && len(result.Reasons) == 0 {
				t.Fatal("missing denial reason")
			}
		})
	}
	a := eligibleTestApplication(now)
	if a.Eligibility(now, "other-vehicle").CanAcceptRides {
		t.Fatal("another vehicle was authorized")
	}
	a.Driver.LicenseExpiry = &now
	a.Documents[0].ExpiresAt = &now
	if !a.Eligibility(now, "").CanAcceptRides {
		t.Fatal("licence should be valid throughout its expiry date")
	}
}

func TestRequiredRejectedEvidenceCannotBeResubmittedUnchanged(t *testing.T) {
	now := time.Now()
	a := eligibleTestApplication(now)
	a.Documents[0].VerificationStatus = domain.VerificationRejected
	if driverDocsReady(a.Documents, now, false) {
		t.Fatal("rejected licence accepted for resubmission")
	}
	a = eligibleTestApplication(now)
	a.Vehicles[0].Documents[1].VerificationStatus = domain.VerificationRejected
	if vehicleDocsReady(a.Vehicles[0].Documents, now, false) {
		t.Fatal("rejected insurance accepted for resubmission")
	}
}

func TestDriverDocumentValidation(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("<script>not an image</script>"), []byte("%PDF-1.4 truncated"), make([]byte, MaxDocumentBytes+1)} {
		if _, _, _, err := sanitizeDocument(data); err == nil {
			t.Fatal("invalid document accepted")
		}
	}
}
