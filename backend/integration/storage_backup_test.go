package integration_test

import (
	"backend/common/media"
	"backend/common/mediaops"
	"backend/common/observability"
	"bytes"
	"context"
	"encoding/json"
	"github.com/minio/minio-go/v7"
	"image/color"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestIntegrationOperationalMetrics(t *testing.T) {
	f := newFixture(t)
	response := httptest.NewRecorder()
	observability.Metrics(f.DB, func() int { return 2 })(response, httptest.NewRequest("GET", "/metrics", nil))
	body := response.Body.String()
	for _, metric := range []string{"infinitechat_db_up 1", "infinitechat_ws_online_users 2", "infinitechat_outbox_pending ", "infinitechat_outbox_quarantined ", "infinitechat_event_dead_letters ", "infinitechat_refunds_due ", "infinitechat_refund_retries "} {
		if !strings.Contains(body, metric) {
			t.Fatalf("missing operational metric %s: %s", metric, body)
		}
	}
	if strings.Contains(body, "infinitechat_metrics_query_error") || strings.Contains(body, "@infinitechat.test") {
		t.Fatal("invalid operational metric output", body)
	}
}

func TestIntegrationPublicPresignerAndVerifiedMediaRestore(t *testing.T) {
	f := newFixture(t)
	internal := testMedia(t, f)
	ctx := context.Background()
	settings := internal.Config
	settings.PublicEndpoint = "http://127.0.0.1:1"
	settings.Region = "us-east-1"
	service, err := media.New(ctx, f.DB, settings)
	if err != nil {
		t.Fatal(err)
	}
	data := pngImage(t, color.White)
	grant, err := service.Issue(ctx, f.Users[0].ID, "avatar", "image/png", "avatar.png", 0, 0)
	if err != nil || !strings.HasPrefix(grant.UploadURL, "http://127.0.0.1:1/") {
		t.Fatal("public signer used internal network address", grant.UploadURL, err)
	}
	if _, err := service.Client.PutObject(ctx, settings.Bucket, grant.UploadFields["key"], bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: "image/png"}); err != nil {
		t.Fatal(err)
	}
	id, _ := strconv.ParseInt(grant.UploadID, 10, 64)
	if _, err := service.Complete(ctx, f.Users[0].ID, id); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	report, err := mediaops.Export(ctx, f.DB, service.Client, settings.Bucket, dir)
	if err != nil || report.Objects != 1 || report.Bytes != int64(len(data)) {
		t.Fatal("object backup failed", report, err)
	}
	manifest, err := mediaops.ReadManifest(dir)
	if err != nil || len(manifest.Objects) != 1 {
		t.Fatal(err)
	}
	entry := manifest.Objects[0]
	if err := service.Client.RemoveObject(ctx, settings.Bucket, entry.Key, minio.RemoveObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	report, err = mediaops.Import(ctx, f.DB, service.Client, settings.Bucket, dir, false)
	if err != nil || report.Objects != 1 {
		t.Fatal("object restore failed", report, err)
	}
	object, err := service.Client.GetObject(ctx, settings.Bucket, entry.Key, minio.GetObjectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	restored, err := io.ReadAll(object)
	object.Close()
	if err != nil || !bytes.Equal(restored, data) {
		t.Fatal("restored object differs", err)
	}
	if err := os.WriteFile(filepath.Join(dir, entry.File), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mediaops.Import(ctx, f.DB, service.Client, settings.Bucket, dir, false); err == nil {
		t.Fatal("corrupt backup was accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, entry.File), data, 0600); err != nil {
		t.Fatal(err)
	}
	manifest.Objects[0].File = "../outside.blob"
	encoded, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mediaops.ReadManifest(dir); err == nil {
		t.Fatal("path traversal manifest accepted")
	}
}
