// acceptance drives a deployed backend using public HTTP/WS and private Mailpit.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type login struct {
	ID      string `json:"userId"`
	Account string `json:"account"`
	Token   string `json:"token"`
	Refresh string `json:"refreshToken"`
	WSURL   string `json:"wsServerUri"`
}
type runner struct {
	base, mail, password string
	client               *http.Client
	users                []login
	steps                []string
	mailIDs              []string
	faults               bool
}

func localURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Host == "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
}
func id(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid decimal ID")
	}
	return n, nil
}
func (r *runner) step(value string) {
	r.steps = append(r.steps, value)
	fmt.Println("verified:", value)
}
func main() {
	base := flag.String("base", "http://127.0.0.1:10010", "Gateway loopback URL")
	mail := flag.String("mail", "http://127.0.0.1:18025", "Mailpit loopback URL")
	report := flag.String("report", "", "report output path")
	faults := flag.Bool("faults", false, "restart task-owned Realtime and Kafka containers")
	flag.Parse()
	if !localURL(*base) || !localURL(*mail) {
		log.Fatal("acceptance only targets loopback deployments")
	}
	secret := make([]byte, 18)
	if _, err := rand.Read(secret); err != nil {
		log.Fatal(err)
	}
	r := &runner{base: strings.TrimRight(*base, "/"), mail: strings.TrimRight(*mail, "/"), password: "A!" + hex.EncodeToString(secret), client: &http.Client{Timeout: 10 * time.Second}, faults: *faults}
	err := r.run()
	result := struct {
		Completed bool      `json:"completed"`
		Accounts  int       `json:"accounts"`
		Steps     []string  `json:"steps"`
		At        time.Time `json:"at"`
	}{err == nil, len(r.users), r.steps, time.Now().UTC()}
	data, _ := json.MarshalIndent(result, "", "  ")
	if *report != "" {
		if e := os.WriteFile(*report, data, 0600); e != nil {
			log.Fatal(e)
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(data))
}
