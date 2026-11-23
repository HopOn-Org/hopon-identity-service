package driver

import (
	"hopon-identity-service/internal/domain"
	"time"
)

func DriverResponse(d domain.DriverProfile) map[string]any {
	return map[string]any{"id": d.ID, "user_id": d.UserID, "license_number": d.LicenseNumber, "license_expiry": dateString(d.LicenseExpiry), "verification_status": d.VerificationStatus, "submitted_at": d.SubmittedAt, "reviewed_by": d.ReviewedBy, "reviewed_at": d.ReviewedAt, "rejection_reason": d.RejectionReason, "created_at": d.CreatedAt, "updated_at": d.UpdatedAt}
}
func dateString(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Format("2006-01-02")
}
func documentResponse(id, kind string, status domain.VerificationStatus, expiry, reviewedAt *time.Time, reviewedBy, reason *string) map[string]any {
	return map[string]any{"id": id, "document_type": kind, "verification_status": status, "expires_at": dateString(expiry), "reviewed_at": reviewedAt, "reviewed_by": reviewedBy, "rejection_reason": reason}
}
func (a Application) Response(now time.Time) map[string]any {
	docs := []map[string]any{}
	for _, d := range a.Documents {
		docs = append(docs, documentResponse(d.ID, string(d.DocumentType), d.VerificationStatus, d.ExpiresAt, d.ReviewedAt, d.ReviewedBy, d.RejectionReason))
	}
	vehicles := []map[string]any{}
	for _, v := range a.Vehicles {
		vdocs := []map[string]any{}
		for _, d := range v.Documents {
			vdocs = append(vdocs, documentResponse(d.ID, string(d.DocumentType), d.VerificationStatus, d.ExpiresAt, d.ReviewedAt, d.ReviewedBy, d.RejectionReason))
		}
		x := v.Vehicle
		vehicles = append(vehicles, map[string]any{"id": x.ID, "driver_id": x.DriverID, "registration_number": x.RegistrationNumber, "vehicle_type": x.VehicleType, "make": x.Make, "model": x.Model, "manufacture_year": x.ManufactureYear, "color": x.Color, "verification_status": x.VerificationStatus, "reviewed_by": x.ReviewedBy, "reviewed_at": x.ReviewedAt, "rejection_reason": x.RejectionReason, "documents": vdocs})
	}
	return map[string]any{"user": map[string]any{"id": a.User.ID, "first_name": a.User.FirstName, "last_name": a.User.LastName, "email": a.User.Email}, "driver": DriverResponse(a.Driver), "onboarding_status": a.OnboardingStatus(now), "documents": docs, "vehicles": vehicles, "eligibility": a.Eligibility(now, "")}
}
