package gcs

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cloud.google.com/go/storage"
	"google.golang.org/api/option"
)

func TestUploadAndDelete(t *testing.T) {
	posted, deleted := false, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			if strings.Contains(r.URL.Path, "missing.png") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":404,"message":"not found"}}`))
				return
			}
			deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost || r.URL.Query().Get("ifGenerationMatch") != "0" {
			t.Error("upload must create a new object without overwriting")
		}
		payload, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(payload), "image/png") || !strings.Contains(string(payload), "image-data") {
			t.Error("upload omitted image bytes or content type")
		}
		posted = true
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"bucket": "test-bucket", "name": "profile-photos/user/photo.png", "generation": "1", "size": "10"})
	}))
	defer server.Close()
	client, err := storage.NewClient(context.Background(), option.WithEndpoint(server.URL), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	store := &PhotoStorage{client: client, bucket: "test-bucket"}
	link, err := store.Upload(context.Background(), "profile-photos/user/photo.png", "image/png", []byte("image-data"))
	if err != nil {
		t.Fatal(err)
	}
	if link != "https://storage.googleapis.com/test-bucket/profile-photos/user/photo.png" || !posted {
		t.Fatal("incorrect persisted URL")
	}
	if err := store.Delete(context.Background(), "profile-photos/user/photo.png"); err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("object was not deleted")
	}
	if err := store.Delete(context.Background(), "profile-photos/user/missing.png"); err != nil {
		t.Fatalf("missing object should count as deleted: %v", err)
	}
}
