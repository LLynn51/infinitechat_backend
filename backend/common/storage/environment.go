package storage

import (
	"fmt"
	"github.com/go-sql-driver/mysql"
	"net"
	"os"
	"time"
)

// EnvironmentDSN supports secret-file loading before constructing CLI settings.
// Explicit MYSQL_DSN remains supported for existing local/test invocations.
func EnvironmentDSN() (string, error) {
	if value := os.Getenv("MYSQL_DSN"); value != "" {
		return value, nil
	}
	c := mysql.NewConfig()
	c.User = os.Getenv("MYSQL_USER")
	c.Passwd = os.Getenv("MYSQL_PASSWORD")
	c.DBName = os.Getenv("MYSQL_DATABASE")
	host := os.Getenv("MYSQL_HOST")
	port := os.Getenv("MYSQL_PORT")
	if host == "" {
		host = "mysql"
	}
	if port == "" {
		port = "3306"
	}
	if c.User == "" || c.DBName == "" {
		return "", fmt.Errorf("MYSQL_DSN or database environment is required")
	}
	c.Net = "tcp"
	c.Addr = net.JoinHostPort(host, port)
	c.ParseTime = true
	c.Loc = time.UTC
	c.Params = map[string]string{"charset": "utf8mb4"}
	return c.FormatDSN(), nil
}
