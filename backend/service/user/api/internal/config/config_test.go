package config

import (
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestLoadLocalConfigFromEnvironment(t *testing.T) {
	t.Setenv("MYSQL_HOST", "127.0.0.1")
	t.Setenv("MYSQL_PORT", "3306")
	t.Setenv("MYSQL_DATABASE", "infiniteChat")
	t.Setenv("MYSQL_USER", "test_user")
	t.Setenv("MYSQL_PASSWORD", "test_password")
	t.Setenv("REDIS_HOST", "127.0.0.1")
	t.Setenv("REDIS_PORT", "6379")
	t.Setenv("REDIS_PASSWORD", "test_redis_password")
	t.Setenv("ETCD_ENDPOINT", "127.0.0.1:2379")
	t.Setenv("KAFKA_BROKER", "127.0.0.1:9092")
	t.Setenv("MINIO_ENDPOINT", "http://127.0.0.1:9000")
	t.Setenv("MINIO_ACCESS_KEY", "test_access_key")
	t.Setenv("MINIO_SECRET_KEY", "test_secret_key")
	t.Setenv("MINIO_BUCKET", "infinitechat")

	var c Config
	if err := conf.Load("../../etc/user-api.yaml", &c, conf.UseEnv()); err != nil {
		t.Fatalf("load config: %v", err)
	}

	if !strings.Contains(c.DataSource, "test_user:test_password@tcp(127.0.0.1:3306)") {
		t.Fatalf("unexpected data source: %q", c.DataSource)
	}
	if c.Redis.Host != "127.0.0.1:6379" || c.Redis.Pass != "test_redis_password" {
		t.Fatalf("unexpected redis config: host=%q", c.Redis.Host)
	}
	if len(c.Etcd.Endpoints) != 1 || c.Etcd.Endpoints[0] != "127.0.0.1:2379" {
		t.Fatalf("unexpected etcd endpoints: %v", c.Etcd.Endpoints)
	}
	if len(c.Kafka.Brokers) != 1 || c.Kafka.Brokers[0] != "127.0.0.1:9092" {
		t.Fatalf("unexpected kafka brokers: %v", c.Kafka.Brokers)
	}
	if c.Minio.SecretKey != "test_secret_key" || c.Minio.Bucket != "infinitechat" {
		t.Fatal("minio environment values were not loaded")
	}
}
