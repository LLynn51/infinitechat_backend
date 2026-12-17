package main

import (
	"backend/common/mediaops"
	"backend/common/runtimeconfig"
	"backend/common/storage"
	"context"
	"encoding/json"
	"flag"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"log"
	"net/url"
	"os"
	"time"
)

func main() {
	runtimeconfig.MustLoadSecrets()
	mode := flag.String("mode", "export", "export, import or gc")
	dir := flag.String("dir", "/backup/objects", "object manifest directory")
	apply := flag.Bool("apply", false, "apply GC deletion")
	change := flag.Bool("allow-bucket-change", false, "allow importing into a different configured bucket")
	age := flag.Duration("older-than", 24*time.Hour, "minimum GC age")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	dsn, err := storage.EnvironmentDSN()
	if err != nil {
		log.Fatal(err)
	}
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	endpoint, err := url.Parse(os.Getenv("MINIO_ENDPOINT"))
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		log.Fatal("valid MINIO_ENDPOINT required")
	}
	client, err := minio.New(endpoint.Host, &minio.Options{Secure: endpoint.Scheme == "https", Region: os.Getenv("MINIO_REGION"), Creds: credentials.NewStaticV4(os.Getenv("MINIO_ACCESS_KEY"), os.Getenv("MINIO_SECRET_KEY"), "")})
	if err != nil {
		log.Fatal(err)
	}
	bucket := os.Getenv("MINIO_BUCKET")
	if bucket == "" {
		log.Fatal("MINIO_BUCKET required")
	}
	var report mediaops.Report
	switch *mode {
	case "export":
		report, err = mediaops.Export(ctx, db, client, bucket, *dir)
	case "import":
		report, err = mediaops.Import(ctx, db, client, bucket, *dir, *change)
	case "gc":
		report, err = mediaops.Collect(ctx, db, client, bucket, *age, *apply)
	default:
		log.Fatal("unsupported storage operation")
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		log.Fatal(err)
	}
}
