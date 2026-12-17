// Package runtimeconfig loads optional deployment secret files before config parsing.
package runtimeconfig

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
)

var secretNames = []string{"MYSQL_PASSWORD", "OTP_SECRET", "RPC_SECRET", "PROXY_SECRET", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY", "SMTP_USER", "SMTP_PASSWORD", "SMS_KEY", "BUS_USERNAME", "BUS_PASSWORD", "ETCD_USERNAME", "ETCD_PASSWORD"}

func LoadSecretFiles() error {
	for _, name := range secretNames {
		path := os.Getenv(name + "_FILE")
		if path == "" {
			continue
		}
		if os.Getenv(name) != "" {
			return fmt.Errorf("configure %s using a value or file, not both", name)
		}
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("cannot read bounded secret file for %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(file, 16385))
		file.Close()
		if err != nil || len(data) > 16384 {
			return fmt.Errorf("cannot read bounded secret file for %s", name)
		}
		value := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
		if value == "" || strings.ContainsAny(value, "\x00\r\n") {
			return fmt.Errorf("invalid secret file value for %s", name)
		}
		if err := os.Setenv(name, value); err != nil {
			return fmt.Errorf("cannot initialize %s", name)
		}
	}
	return nil
}
func MustLoadSecrets() {
	if err := LoadSecretFiles(); err != nil {
		log.Fatal(err)
	}
}
