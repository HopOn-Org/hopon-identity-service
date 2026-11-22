package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"hopon-identity-service/internal/adapter/inbound/http/handler"
	"hopon-identity-service/internal/domain"
	"hopon-identity-service/internal/usecase/user"
)

type uploadPhotoFunc func(context.Context, string, []byte) (domain.User, error)

func (f uploadPhotoFunc) Execute(ctx context.Context, subject string, data []byte) (domain.User, error) {
	return f(ctx, subject, data)
}

func TestPhotoRoute(t *testing.T) {
	for _, tc := range []struct {
		name, token, field string
		count, size, want  int
	}{
		{"authenticated", "valid", "photo", 1, 10, 200},
		{"unauthenticated", "", "photo", 1, 10, 401},
		{"wrong field", "valid", "file", 1, 10, 400},
		{"missing", "valid", "photo", 0, 0, 400},
		{"duplicate", "valid", "photo", 2, 10, 400},
		{"too large", "valid", "photo", 1, user.MaxPhotoBytes + 1, 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			router := NewRouter(Dependencies{TokenValidator: profileValidator{}, Users: handler.NewUserHandler(nil, nil, uploadPhotoFunc(func(_ context.Context, subject string, data []byte) (domain.User, error) {
				calls++
				if subject != "verified-sub" || len(data) != tc.size {
					t.Fatal("upload did not use authenticated subject or file data")
				}
				link := "https://storage.googleapis.com/test/photo.png"
				return domain.User{ID: "local", ProfilePhotoURL: &link}, nil
			}))})
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for i := 0; i < tc.count; i++ {
				part, err := writer.CreateFormFile(tc.field, "photo.png")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = part.Write(make([]byte, tc.size)); err != nil {
					t.Fatal(err)
				}
			}
			writer.Close()
			req := httptest.NewRequest("PUT", "/api/v1/users/me/photo?user_id=attacker", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status %d: %s", res.Code, res.Body.String())
			}
			if tc.want != 200 && calls != 0 {
				t.Fatal("invalid request reached uploader")
			}
			if tc.want == 200 {
				var result map[string]any
				if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result["profile_photo_url"] == nil {
					t.Fatal("missing photo URL")
				}
			}
		})
	}
}

func TestRemovePhotoRoute(t *testing.T) {
	for _, tc := range []struct {
		name, token string
		err         error
		disabled    bool
		want        int
	}{
		{name: "remove", token: "valid", want: 200},
		{name: "authentication required", want: 401},
		{name: "suspended", token: "valid", err: domain.ErrAccountSuspended, want: 403},
		{name: "missing user", token: "valid", err: domain.ErrNotFound, want: 404},
		{name: "concurrent change", token: "valid", err: user.ErrPhotoConflict, want: 409},
		{name: "storage unavailable", token: "valid", err: user.ErrPhotoStorage, want: 503},
		{name: "not configured", token: "valid", disabled: true, want: 503},
		{name: "database error", token: "valid", err: errors.New("database unavailable"), want: 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := handler.NewUserHandler(nil, nil)
			if !tc.disabled {
				h.WithPhotoRemover(getUserFunc(func(_ context.Context, subject string) (domain.User, error) {
					calls++
					if subject != "verified-sub" {
						t.Fatal("trusted client user ID")
					}
					return domain.User{ID: "local", Status: domain.UserStatusActive}, tc.err
				}))
			}
			router := NewRouter(Dependencies{TokenValidator: profileValidator{}, Users: h})
			req := httptest.NewRequest("DELETE", "/api/v1/users/me/photo?user_id=attacker", nil)
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status %d: %s", res.Code, res.Body.String())
			}
			if (tc.token == "" || tc.disabled) && calls != 0 {
				t.Fatal("unauthorized or disabled request reached remover")
			}
			if tc.want == 200 {
				var result map[string]any
				if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				value, ok := result["profile_photo_url"]
				if !ok || value != nil {
					t.Fatal("missing null photo URL")
				}
			}
		})
	}
}
