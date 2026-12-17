// Package mediaops backs up immutable published media with verified manifests.
package mediaops

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/minio/minio-go/v7"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type Entry struct {
	Key         string `json:"key"`
	File        string `json:"file"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"contentType"`
}
type Manifest struct {
	Version   int       `json:"version"`
	Bucket    string    `json:"bucket"`
	CreatedAt time.Time `json:"createdAt"`
	Objects   []Entry   `json:"objects"`
}
type Report struct {
	Objects int   `json:"objects"`
	Bytes   int64 `json:"bytes"`
	Skipped int   `json:"skipped"`
}

var objectPattern = regexp.MustCompile(`^objects/[1-9][0-9]*/[1-9][0-9]*/[a-f0-9]{64}$`)
var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func fileFor(key string) string { return fmt.Sprintf("%x.blob", sha256.Sum256([]byte(key))) }
func check(e Entry) error {
	if !objectPattern.MatchString(e.Key) || e.File != fileFor(e.Key) || !hashPattern.MatchString(e.SHA256) || e.Size < 1 || e.Size > 5<<20 || (e.ContentType != "image/png" && e.ContentType != "image/jpeg" && e.ContentType != "image/gif") {
		return fmt.Errorf("invalid object manifest entry")
	}
	return nil
}
func records(ctx context.Context, db *sql.DB) ([]Entry, error) {
	rows, err := db.QueryContext(ctx, "SELECT final_key,size_bytes,sha256,content_type FROM media_upload WHERE status=1 ORDER BY upload_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Key, &e.Size, &e.SHA256, &e.ContentType); err != nil {
			return nil, err
		}
		e.File = fileFor(e.Key)
		if err := check(e); err != nil {
			return nil, err
		}
		entries = append(entries, e)
		if len(entries) > 50000 {
			return nil, fmt.Errorf("published media exceeds manifest limit of 50000 objects")
		}
	}
	return entries, rows.Err()
}

func Export(ctx context.Context, db *sql.DB, client *minio.Client, bucket, dir string) (Report, error) {
	var report Report
	entries, err := records(ctx, db)
	if err != nil {
		return report, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return report, err
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		return report, fmt.Errorf("backup directory already has a manifest")
	}
	for _, e := range entries {
		object, err := client.GetObject(ctx, bucket, e.Key, minio.GetObjectOptions{})
		if err != nil {
			return report, err
		}
		file, err := os.OpenFile(filepath.Join(dir, e.File), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			object.Close()
			return report, err
		}
		hash := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(file, hash), io.LimitReader(object, e.Size+1))
		closeErr := file.Close()
		object.Close()
		if copyErr != nil {
			return report, copyErr
		}
		if closeErr != nil {
			return report, closeErr
		}
		if n != e.Size || hex.EncodeToString(hash.Sum(nil)) != e.SHA256 {
			return report, fmt.Errorf("published object checksum mismatch")
		}
		report.Objects++
		report.Bytes += n
	}
	manifest := Manifest{1, bucket, time.Now().UTC(), entries}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return report, err
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
		return report, err
	}
	return report, nil
}

func ReadManifest(dir string) (Manifest, error) {
	var manifest Manifest
	file, err := os.Open(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return manifest, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<20)+1))
	if err != nil || len(data) > 64<<20 {
		return manifest, fmt.Errorf("cannot read bounded manifest")
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if manifest.Version != 1 || manifest.Bucket == "" || len(manifest.Objects) > 50000 {
		return manifest, fmt.Errorf("unsupported manifest")
	}
	seen := map[string]bool{}
	for _, e := range manifest.Objects {
		if err := check(e); err != nil {
			return manifest, err
		}
		if seen[e.Key] {
			return manifest, fmt.Errorf("duplicate manifest object")
		}
		seen[e.Key] = true
	}
	return manifest, nil
}
func Import(ctx context.Context, db *sql.DB, client *minio.Client, bucket, dir string, allowBucketChange bool) (Report, error) {
	var report Report
	manifest, err := ReadManifest(dir)
	if err != nil {
		return report, err
	}
	if manifest.Bucket != bucket && !allowBucketChange {
		return report, fmt.Errorf("target bucket differs; explicit permission required")
	}
	expected, err := records(ctx, db)
	if err != nil {
		return report, err
	}
	wanted := map[string]Entry{}
	available := map[string]Entry{}
	for _, e := range expected {
		wanted[e.Key] = e
	}
	for _, e := range manifest.Objects {
		available[e.Key] = e
	}
	for key, e := range wanted {
		backup, ok := available[key]
		if !ok || backup.SHA256 != e.SHA256 || backup.Size != e.Size || backup.ContentType != e.ContentType {
			return report, fmt.Errorf("backup does not cover the database's published media")
		}
	}
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return report, err
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			return report, err
		}
	}
	for _, e := range manifest.Objects {
		if _, ok := wanted[e.Key]; !ok {
			report.Skipped++
			continue
		}
		file, err := os.Open(filepath.Join(dir, e.File))
		if err != nil {
			return report, err
		}
		hash := sha256.New()
		n, err := io.Copy(hash, io.LimitReader(file, e.Size+1))
		if err != nil || n != e.Size || hex.EncodeToString(hash.Sum(nil)) != e.SHA256 {
			file.Close()
			return report, fmt.Errorf("backup object checksum mismatch")
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			file.Close()
			return report, err
		}
		_, err = client.PutObject(ctx, bucket, e.Key, file, e.Size, minio.PutObjectOptions{ContentType: e.ContentType})
		file.Close()
		if err != nil {
			return report, err
		}
		report.Objects++
		report.Bytes += e.Size
	}
	return report, nil
}

// Collect is dry-run unless apply is explicit. The grace period exceeds signed
// upload/finalization lifetimes; only the app's immutable object key format is eligible.
func Collect(ctx context.Context, db *sql.DB, client *minio.Client, bucket string, age time.Duration, apply bool) (Report, error) {
	var report Report
	if age < time.Hour {
		return report, fmt.Errorf("object GC grace must be at least one hour")
	}
	entries, err := records(ctx, db)
	if err != nil {
		return report, err
	}
	referenced := map[string]bool{}
	for _, e := range entries {
		referenced[e.Key] = true
	}
	cutoff := time.Now().Add(-age)
	for object := range client.ListObjects(ctx, bucket, minio.ListObjectsOptions{Prefix: "objects/", Recursive: true}) {
		if object.Err != nil {
			return report, object.Err
		}
		if !objectPattern.MatchString(object.Key) || referenced[object.Key] || !object.LastModified.Before(cutoff) {
			report.Skipped++
			continue
		}
		report.Objects++
		report.Bytes += object.Size
		if apply {
			if err := client.RemoveObject(ctx, bucket, object.Key, minio.RemoveObjectOptions{}); err != nil {
				return report, err
			}
		}
	}
	return report, nil
}
