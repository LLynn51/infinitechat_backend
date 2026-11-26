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

	var c Config
	if err := conf.Load("../../etc/user.yaml", &c, conf.UseEnv()); err != nil {
		t.Fatalf("load config: %v", err)
	}

	if !strings.Contains(c.DataSource, "test_user:test_password@tcp(127.0.0.1:3306)") {
		t.Fatalf("unexpected data source: %q", c.DataSource)
	}
	if c.UserRedis.Host != "127.0.0.1:6379" || c.UserRedis.Pass != "test_redis_password" {
		t.Fatalf("unexpected redis config: host=%q", c.UserRedis.Host)
	}
	if len(c.Etcd.Hosts) != 1 || c.Etcd.Hosts[0] != "127.0.0.1:2379" {
		t.Fatalf("unexpected etcd hosts: %v", c.Etcd.Hosts)
	}
}
