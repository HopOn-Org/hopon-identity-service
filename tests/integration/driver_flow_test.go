package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	apphttp "hopon-identity-service/internal/adapter/inbound/http"
	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/adapter/outbound/postgres"
	"hopon-identity-service/internal/bootstrap"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/platform/security"
	"hopon-identity-service/internal/usecase/driver"
	"hopon-identity-service/internal/usecase/passenger"
	"hopon-identity-service/internal/usecase/phoneverification"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type driverTestIdentities struct {
	*authTestIdentityProvider
	syncFailure bool
}

func (i *driverTestIdentities) SyncPassengerProfile(ctx context.Context, value domain.User) error {
	if i.syncFailure {
		return errors.New("test profile sync failure")
	}
	return i.authTestIdentityProvider.SyncPassengerProfile(ctx, value)
}

func (i *driverTestIdentities) AssignRealmRole(_ context.Context, _ string, role domain.IdentityRole) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if role != domain.IdentityRolePassenger && role != domain.IdentityRoleDriver {
		return domain.ErrForbidden
	}
	if i.roleFailure {
		return errors.New("test role failure")
	}
	return nil
}

type driverFlowValidator struct {
	users map[string]security.AuthenticatedUser
}

func (v *driverFlowValidator) Validate(_ context.Context, token string) (security.AuthenticatedUser, error) {
	p, ok := v.users[token]
	if !ok {
		return p, domain.ErrUnauthorized
	}
	return p, nil
}

type driverObject struct {
	data []byte
	mime string
}
type driverTestStorage struct {
	mu      sync.Mutex
	objects map[string]driverObject
}

func (s *driverTestStorage) Upload(_ context.Context, key, mime string, data []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = driverObject{data: append([]byte(nil), data...), mime: mime}
	return "https://private.example/" + key, nil
}
func (s *driverTestStorage) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}
func (s *driverTestStorage) Read(_ context.Context, key string) ([]byte, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	obj, ok := s.objects[key]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return append([]byte(nil), obj.data...), obj.mime, nil
}

func TestDriverRegistrationOnboardingReviewAndLogin(t *testing.T) {
	pool := internalAuthTestPool(t)
	ctx := context.Background()
	codec, err := security.NewOTPVerifier(strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	generator := &captureInternalGenerator{source: codec}
	identities := &driverTestIdentities{authTestIdentityProvider: &authTestIdentityProvider{byName: map[string]domain.Identity{}, byID: map[string]domain.Identity{}}}
	secret := strings.Repeat("s", 64)
	parts, err := bootstrap.BuildInternalAuth(bootstrap.InternalAuthDependencies{Pool: pool, InternalToken: secret, RequestOTP: phoneverification.NewRequestOTP(postgres.NewPhoneVerificationRepository(pool), generator, codec), OTPMatcher: codec, Identities: identities, Register: passenger.NewRegister(postgres.NewPassengerRegistrationStore(pool), identities), DriverRegister: driver.NewRegister(postgres.NewDriverRegistrationStore(pool), identities)})
	if err != nil {
		t.Fatal(err)
	}
	users := postgres.NewUserRepository(pool)
	admin, err := users.Create(ctx, domain.User{KeycloakUserID: randomID(t), FirstName: "Admin", LastName: "Reviewer", Status: domain.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.Create(ctx, domain.User{KeycloakUserID: randomID(t), FirstName: "Other", LastName: "Driver", Status: domain.UserStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := postgres.NewDriverRepository(pool).Create(ctx, domain.DriverProfile{UserID: other.ID, VerificationStatus: domain.VerificationPending}); err != nil {
		t.Fatal(err)
	}
	validator := &driverFlowValidator{users: map[string]security.AuthenticatedUser{"admin": {KeycloakID: admin.KeycloakUserID, RealmRoles: []string{"ADMIN"}}, "other": {KeycloakID: other.KeycloakUserID, RealmRoles: []string{"DRIVER"}}}}
	storage := &driverTestStorage{objects: map[string]driverObject{}}
	workflow := handler.NewDriverHandler(driver.NewService(postgres.NewDriverWorkflowStore(pool), storage))
	router := apphttp.NewRouter(apphttp.Dependencies{InternalAuth: parts.Handler, DriverAuth: parts.DriverHandler, InternalAuthenticate: parts.Middleware, Drivers: workflow, TokenValidator: validator})
	call := func(method, path, token string, body any, want int) map[string]any {
		t.Helper()
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if token == "internal" {
			req.Header.Set("X-HopOn-Internal-Token", secret)
		} else if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, res.Code, want, res.Body.String())
		}
		if res.Code == 200 && (strings.Contains(res.Body.String(), "storage_key") || strings.Contains(res.Body.String(), "private.example")) {
			t.Fatal("private document reference leaked")
		}
		var result map[string]any
		if strings.Contains(res.Header().Get("Content-Type"), "application/json") {
			if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	request := func(phone, client string) (string, string) {
		t.Helper()
		result := call("POST", "/internal/auth/otp/request", "internal", map[string]any{"phone_number": phone, "client_id": client}, 200)
		return result["otp_session_id"].(string), generator.code()
	}
	verify := func(session, code, client string, want int) map[string]any {
		t.Helper()
		return call("POST", "/internal/auth/otp/verify", "internal", map[string]any{"otp_session_id": session, "otp_code": code, "client_id": client}, want)
	}
	register := func(proof, client, path string, want int) map[string]any {
		t.Helper()
		return call("POST", path, "internal", map[string]any{"registration_proof": proof, "first_name": "First", "last_name": "Driver", "client_id": client}, want)
	}
	const driverClient = "hopon-driver-app"
	const passengerClient = "hopon-passenger-app"
	const phone = "+94770000701"
	session, code := request(phone, driverClient)
	verify(session, code, passengerClient, 401)
	proof := verify(session, code, driverClient, 200)["registration_proof"].(string)
	register(proof, passengerClient, "/internal/auth/passenger/register", 401)
	registered := register(proof, driverClient, "/internal/auth/driver/register", 200)
	id := registered["keycloak_user_id"].(string)
	validator.users["driver"] = security.AuthenticatedUser{KeycloakID: id, RealmRoles: []string{"DRIVER"}}
	validator.users["self-admin"] = security.AuthenticatedUser{KeycloakID: id, RealmRoles: []string{"ADMIN"}}
	register(proof, driverClient, "/internal/auth/driver/register", 401)
	a := call("GET", "/api/v1/drivers/me", "driver", nil, 200)
	if a["onboarding_status"] != "INCOMPLETE" {
		t.Fatal("new driver should continue onboarding")
	}
	driverID := a["driver"].(map[string]any)["id"].(string)
	var passengerCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM passenger_profiles WHERE user_id=(SELECT id FROM users WHERE keycloak_user_id=$1)`, id).Scan(&passengerCount); err != nil || passengerCount != 0 {
		t.Fatal("driver registration created a passenger profile")
	}
	login := func() {
		t.Helper()
		sid, otp := request(phone, driverClient)
		result := verify(sid, otp, driverClient, 200)
		if result["status"] != "EXISTING" || result["keycloak_user_id"] != id {
			t.Fatal("onboarding status prevented driver login")
		}
	}
	login()
	call("GET", "/api/v1/drivers/me", "", nil, 401)
	call("POST", "/api/v1/drivers/me/submit", "driver", nil, 409)
	call("POST", "/api/v1/admin/drivers/"+driverID+"/review", "driver", map[string]any{"status": "APPROVED"}, 403)
	call("POST", "/api/v1/admin/drivers/"+driverID+"/review", "self-admin", map[string]any{"status": "APPROVED"}, 403)
	expiry := time.Now().UTC().AddDate(2, 0, 0).Format("2006-01-02")
	call("PUT", "/api/v1/drivers/me/license", "driver", map[string]any{"license_number": "LIC-7001", "license_expiry": expiry, "status": "APPROVED"}, 400)
	call("PUT", "/api/v1/drivers/me/license", "driver", map[string]any{"license_number": "LIC-7001", "license_expiry": expiry}, 200)
	upload := func(vehicle, kind, date string, want int) map[string]any {
		t.Helper()
		var data bytes.Buffer
		writer := multipart.NewWriter(&data)
		if err := writer.WriteField("document_type", kind); err != nil {
			t.Fatal(err)
		}
		if date != "" {
			writer.WriteField("expires_at", date)
		}
		part, err := writer.CreateFormFile("document", "private.pdf")
		if err != nil {
			t.Fatal(err)
		}
		part.Write([]byte("%PDF-1.4\nprivate-document\n%%EOF\n"))
		writer.Close()
		path := "/api/v1/drivers/me/documents"
		if vehicle != "" {
			path = "/api/v1/drivers/me/vehicles/" + vehicle + "/documents"
		}
		req := httptest.NewRequest("POST", path, &data)
		req.Header.Set("Authorization", "Bearer driver")
		req.Header.Set("Content-Type", writer.FormDataContentType())
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("upload %s got %d want %d: %s", kind, res.Code, want, res.Body.String())
		}
		var result map[string]any
		json.Unmarshal(res.Body.Bytes(), &result)
		if strings.Contains(res.Body.String(), "storage_key") {
			t.Fatal("storage key leaked")
		}
		return result
	}
	upload("", "DRIVING_LICENSE", expiry, 200)
	upload("", "NATIONAL_ID", "", 200)
	vehicleInput := map[string]any{"registration_number": "CAB-7001", "vehicle_type": "CAR", "make": "Toyota", "model": "Aqua", "manufacture_year": 2020, "color": "Blue"}
	a = call("POST", "/api/v1/drivers/me/vehicles", "driver", vehicleInput, 200)
	vehicleID := a["vehicles"].([]any)[0].(map[string]any)["id"].(string)
	if a["vehicles"].([]any)[0].(map[string]any)["registration_number"] != "CAB7001" {
		t.Fatal("vehicle registration was not normalized")
	}
	upload(vehicleID, "REGISTRATION_CERTIFICATE", "", 200)
	a = upload(vehicleID, "INSURANCE_CERTIFICATE", expiry, 200)
	call("PUT", "/api/v1/drivers/me/vehicles/"+vehicleID, "other", vehicleInput, 404)
	call("GET", "/api/v1/drivers/me/eligibility?vehicle_id="+vehicleID, "other", nil, 404)
	call("GET", "/api/v1/admin/drivers", "driver", nil, 403)
	if values := call("GET", "/api/v1/admin/drivers", "admin", nil, 200)["drivers"].([]any); len(values) != 0 {
		t.Fatal("incomplete applications entered review queue")
	}
	a = call("POST", "/api/v1/drivers/me/submit", "driver", nil, 200)
	if a["onboarding_status"] != "PENDING" {
		t.Fatal("submission did not enter review")
	}
	if values := call("GET", "/api/v1/admin/drivers", "admin", nil, 200)["drivers"].([]any); len(values) != 1 {
		t.Fatal("submitted driver missing from queue")
	}
	call("POST", "/api/v1/admin/drivers/"+driverID+"/review", "admin", map[string]any{"status": "APPROVED"}, 409)
	docIDs := map[string]string{}
	for _, value := range a["documents"].([]any) {
		d := value.(map[string]any)
		docIDs[d["document_type"].(string)] = d["id"].(string)
	}
	vehicleDocIDs := map[string]string{}
	for _, value := range a["vehicles"].([]any)[0].(map[string]any)["documents"].([]any) {
		d := value.(map[string]any)
		vehicleDocIDs[d["document_type"].(string)] = d["id"].(string)
	}
	// Private content is available only to its owner or an authenticated admin.
	contentPath := "/api/v1/drivers/me/documents/" + docIDs["NATIONAL_ID"] + "/content"
	call("GET", contentPath, "other", nil, 404)
	req := httptest.NewRequest("GET", contentPath, nil)
	req.Header.Set("Authorization", "Bearer driver")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 200 || res.Header().Get("Content-Disposition") == "" || !strings.Contains(res.Body.String(), "private-document") {
		t.Fatal("owner could not securely download evidence")
	}
	adminBase := "/api/v1/admin/drivers/" + driverID
	for _, docID := range docIDs {
		call("POST", adminBase+"/documents/"+docID+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	}
	for _, docID := range vehicleDocIDs {
		call("POST", adminBase+"/vehicles/"+vehicleID+"/documents/"+docID+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	}
	call("POST", adminBase+"/vehicles/"+vehicleID+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	a = call("POST", adminBase+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	if a["eligibility"].(map[string]any)["can_accept_rides"] != true {
		t.Fatal("approved complete driver cannot drive")
	}
	call("GET", "/internal/drivers/"+driverID+"/eligibility", "", nil, 401)
	if call("GET", "/internal/drivers/"+driverID+"/eligibility?vehicle_id="+vehicleID, "internal", nil, 200)["can_accept_rides"] != true {
		t.Fatal("internal eligibility failed")
	}
	// A document expiry blocks rides immediately even with a still-valid DRIVER JWT.
	if _, err := pool.Exec(ctx, `UPDATE vehicle_documents SET expires_at=current_date-1 WHERE id=$1`, vehicleDocIDs["INSURANCE_CERTIFICATE"]); err != nil {
		t.Fatal(err)
	}
	if call("GET", "/api/v1/drivers/me/eligibility", "driver", nil, 200)["can_accept_rides"] != false {
		t.Fatal("expired insurance allowed rides")
	}
	if _, err := pool.Exec(ctx, `UPDATE vehicle_documents SET expires_at=$2::date WHERE id=$1`, vehicleDocIDs["INSURANCE_CERTIFICATE"], expiry); err != nil {
		t.Fatal(err)
	}
	// Rejection is actionable, and resubmission cannot reuse rejected evidence.
	call("POST", adminBase+"/documents/"+docIDs["NATIONAL_ID"]+"/review", "admin", map[string]any{"status": "REJECTED"}, 400)
	a = call("POST", adminBase+"/documents/"+docIDs["NATIONAL_ID"]+"/review", "admin", map[string]any{"status": "REJECTED", "reason": "Unreadable image"}, 200)
	if a["onboarding_status"] != "REJECTED" {
		t.Fatal("document rejection not visible to driver")
	}
	login()
	call("POST", "/api/v1/drivers/me/submit", "driver", nil, 409)
	upload("", "NATIONAL_ID", "", 200)
	call("POST", "/api/v1/drivers/me/submit", "driver", nil, 200)
	call("POST", adminBase+"/documents/"+docIDs["NATIONAL_ID"]+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	call("POST", adminBase+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	// Updating approved evidence/details invalidates approval and requires review.
	newExpiry := time.Now().UTC().AddDate(3, 0, 0).Format("2006-01-02")
	a = call("PUT", "/api/v1/drivers/me/license", "driver", map[string]any{"license_number": "LIC-7001", "license_expiry": newExpiry}, 200)
	if a["onboarding_status"] != "INCOMPLETE" || a["eligibility"].(map[string]any)["can_accept_rides"] != false {
		t.Fatal("licence edit bypassed reapproval")
	}
	upload("", "DRIVING_LICENSE", newExpiry, 200)
	call("POST", "/api/v1/drivers/me/submit", "driver", nil, 200)
	call("POST", adminBase+"/documents/"+docIDs["DRIVING_LICENSE"]+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	call("POST", adminBase+"/review", "admin", map[string]any{"status": "APPROVED"}, 200)
	a = call("POST", adminBase+"/review", "admin", map[string]any{"status": "SUSPENDED", "reason": "Review required"}, 200)
	if a["eligibility"].(map[string]any)["can_accept_rides"] != false {
		t.Fatal("suspended driver allowed rides")
	}
	login()
	call("PUT", "/api/v1/drivers/me/license", "driver", map[string]any{"license_number": "Changed", "license_expiry": expiry}, 403)
	var auditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM identity_audit_logs WHERE target_user_id=(SELECT id FROM users WHERE keycloak_user_id=$1)`, id).Scan(&auditCount); err != nil || auditCount < 10 {
		t.Fatal("review/change audit trail missing")
	}
	// Passenger -> driver preserves both the shared identity and passenger profile.
	sid, otp := request("+94770000702", passengerClient)
	pProof := verify(sid, otp, passengerClient, 200)["registration_proof"].(string)
	register(pProof, driverClient, "/internal/auth/driver/register", 401)
	pID := register(pProof, passengerClient, "/internal/auth/passenger/register", 200)["keycloak_user_id"].(string)
	sid, otp = request("+94770000702", driverClient)
	dProof := verify(sid, otp, driverClient, 200)["registration_proof"].(string)
	if register(dProof, driverClient, "/internal/auth/driver/register", 200)["keycloak_user_id"] != pID {
		t.Fatal("passenger driver application created another identity")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM passenger_profiles p JOIN driver_profiles d ON d.user_id=p.user_id JOIN users u ON u.id=p.user_id WHERE u.keycloak_user_id=$1`, pID).Scan(&passengerCount); err != nil || passengerCount != 1 {
		t.Fatal("dual-role profiles not preserved")
	}
	// Failed Keycloak role mapping remains recoverable with the same proof.
	sid, otp = request("+94770000703", driverClient)
	retryProof := verify(sid, otp, driverClient, 200)["registration_proof"].(string)
	identities.roleFailure = true
	register(retryProof, driverClient, "/internal/auth/driver/register", 503)
	identities.roleFailure = false
	register(retryProof, driverClient, "/internal/auth/driver/register", 200)
	sid, otp = request("+94770000705", driverClient)
	syncProof := verify(sid, otp, driverClient, 200)["registration_proof"].(string)
	identities.syncFailure = true
	register(syncProof, driverClient, "/internal/auth/driver/register", 503)
	register(syncProof, driverClient, "/internal/auth/driver/register", 503)
	identities.syncFailure = false
	register(syncProof, driverClient, "/internal/auth/driver/register", 200)
	// A driver may independently become a passenger without losing driver state.
	sid, otp = request(phone, passengerClient)
	passengerProof := verify(sid, otp, passengerClient, 200)["registration_proof"].(string)
	if register(passengerProof, passengerClient, "/internal/auth/passenger/register", 200)["keycloak_user_id"] != id {
		t.Fatal("driver-to-passenger registration duplicated the identity")
	}
	// Two independent proofs for one phone cannot create duplicate accounts.
	proofs := []string{}
	for i := 0; i < 2; i++ {
		sid, otp = request("+94770000704", driverClient)
		proofs = append(proofs, verify(sid, otp, driverClient, 200)["registration_proof"].(string))
	}
	type concurrentResult struct {
		code int
		id   string
	}
	results := make(chan concurrentResult, 2)
	var workers sync.WaitGroup
	for _, value := range proofs {
		workers.Add(1)
		go func(proof string) {
			defer workers.Done()
			body, _ := json.Marshal(map[string]any{"registration_proof": proof, "first_name": "Concurrent", "last_name": "Driver", "client_id": driverClient})
			req := httptest.NewRequest("POST", "/internal/auth/driver/register", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-HopOn-Internal-Token", secret)
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			var data map[string]any
			json.Unmarshal(res.Body.Bytes(), &data)
			keycloakID, _ := data["keycloak_user_id"].(string)
			results <- concurrentResult{code: res.Code, id: keycloakID}
		}(value)
	}
	workers.Wait()
	close(results)
	concurrentID := ""
	for result := range results {
		if result.code != 200 || result.id == "" {
			t.Fatalf("concurrent driver registration failed: %d", result.code)
		}
		if concurrentID != "" && concurrentID != result.id {
			t.Fatal("concurrent proofs created different identities")
		}
		concurrentID = result.id
	}
	var registrations int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users u JOIN driver_profiles d ON d.user_id=u.id WHERE u.phone_number='+94770000704'`).Scan(&registrations); err != nil || registrations != 1 {
		t.Fatal("concurrent registration duplicated profiles")
	}
}
