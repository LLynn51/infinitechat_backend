package main

import (
	"context"
	"flag"
	"net/http"
	"os"
	"time"
)

func main() {
	address := flag.String("url", "http://127.0.0.1:10010/readyz", "health URL")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", *address, nil)
	if err != nil {
		os.Exit(1)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Do(req)
	if err != nil {
		os.Exit(1)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		os.Exit(1)
	}
}
