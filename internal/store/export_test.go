package store

import "testing"

// InsertImageUpload stores an image upload whose report carries the image
// reference and digest as JSON, which is how the image report is persisted.
func InsertImageUpload(t *testing.T, s *Store, id string, userID int64, ref, digest string) {
	t.Helper()
	report := `{"kind":"image","image_ref":"` + ref + `","digest":"` + digest + `"}`
	if _, err := s.db.Exec(`INSERT INTO uploads(id, user_id, dir, artifact_path, report, created_at) VALUES(?,?,?,?,?,?)`,
		id, userID, "", "", report, 1); err != nil {
		t.Fatal(err)
	}
}
