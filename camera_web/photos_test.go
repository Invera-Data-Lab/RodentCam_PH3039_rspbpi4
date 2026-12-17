package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPhotoUploadSavesJPEGInRecordDir(t *testing.T) {
	dir := t.TempDir()
	s := &appServer{recordDir: dir}
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 'x', 'y', 0xFF, 0xD9}

	var names []string
	for i := 0; i < 2; i++ { // same second: second shot must get a new name
		rec := httptest.NewRecorder()
		s.handlePhotoUpload(rec, httptest.NewRequest(http.MethodPost, "/api/photos", bytes.NewReader(jpeg)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("upload %d: status %d, body %s", i, rec.Code, rec.Body.String())
		}
		var item recordingItem
		if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, item.Name))
		if err != nil || !bytes.Equal(got, jpeg) {
			t.Fatalf("file %s not saved correctly: %v", item.Name, err)
		}
		names = append(names, item.Name)
	}
	if names[0] == names[1] {
		t.Fatalf("second photo overwrote the first: %v", names)
	}
}

func TestPhotoUploadRejectsNonJPEGAndWrongMethod(t *testing.T) {
	s := &appServer{recordDir: t.TempDir()}

	rec := httptest.NewRecorder()
	s.handlePhotoUpload(rec, httptest.NewRequest(http.MethodPost, "/api/photos", bytes.NewReader([]byte("not an image"))))
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-JPEG: want 415, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	s.handlePhotoUpload(rec, httptest.NewRequest(http.MethodGet, "/api/photos", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: want 405, got %d", rec.Code)
	}

	entries, _ := os.ReadDir(s.recordDir)
	if len(entries) != 0 {
		t.Fatalf("rejected uploads must not create files, found %d", len(entries))
	}
}
