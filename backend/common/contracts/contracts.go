// Package contracts records and checks the original backend's public surface.
package contracts

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed reference.json
var source embed.FS

type Endpoint struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Evidence string `json:"evidence"`
}
type Manifest struct {
	Reference   string     `json:"reference"`
	Revision    string     `json:"revision"`
	HTTP        []Endpoint `json:"http"`
	RPC         []string   `json:"rpc"`
	RPCEvidence string     `json:"rpcEvidence"`
}
type Report struct {
	ReferenceHTTP int      `json:"referenceHttp"`
	CurrentHTTP   int      `json:"currentHttp"`
	ReferenceRPC  int      `json:"referenceRpc"`
	Missing       []string `json:"missing"`
}

var blockPattern = regexp.MustCompile(`@server\s*\(([\s\S]*?)\)\s*service\s+[\w-]+\s*\{([\s\S]*?)\}`)
var prefixPattern = regexp.MustCompile(`prefix:\s*([^\s]+)`)
var routePattern = regexp.MustCompile(`(?m)^\s*(get|post|delete|put|patch)\s+(\S+)`)
var parameterPattern = regexp.MustCompile(`:[a-zA-Z][a-zA-Z0-9_]*`)

func key(method, p string) string {
	return strings.ToUpper(method) + " " + parameterPattern.ReplaceAllString(path.Clean(p), ":id")
}
func Read() (Manifest, error) {
	var m Manifest
	data, err := source.ReadFile("reference.json")
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(data, &m)
	return m, err
}
func evidence(root, value string) error {
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return fmt.Errorf("invalid evidence reference")
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(parts[0])))
	if err != nil {
		return err
	}
	if !strings.Contains(string(data), "func "+parts[1]+"(") {
		return fmt.Errorf("evidence function missing: %s", value)
	}
	return nil
}
func Check(root string) (Report, error) {
	out := Report{Missing: []string{}}
	m, err := Read()
	if err != nil {
		return out, err
	}
	if len(m.HTTP) != 42 || len(m.RPC) != 6 {
		return out, fmt.Errorf("reference scope changed")
	}
	out.ReferenceHTTP = len(m.HTTP)
	out.ReferenceRPC = len(m.RPC)
	current := map[string]bool{}
	for _, relative := range []string{"service/user/api/user.api", "service/offline/api/offline.api", "service/redpacket/api/redpacket.api"} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
		if err != nil {
			return out, err
		}
		for _, block := range blockPattern.FindAllStringSubmatch(string(data), -1) {
			prefix := ""
			if match := prefixPattern.FindStringSubmatch(block[1]); len(match) > 0 {
				prefix = strings.Trim(match[1], `"`)
			}
			for _, route := range routePattern.FindAllStringSubmatch(block[2], -1) {
				current[key(route[1], strings.TrimRight(prefix, "/")+"/"+strings.TrimLeft(route[2], "/"))] = true
			}
		}
	}
	out.CurrentHTTP = len(current)
	for _, endpoint := range m.HTTP {
		if !current[key(endpoint.Method, endpoint.Path)] {
			out.Missing = append(out.Missing, key(endpoint.Method, endpoint.Path))
		}
		if err := evidence(root, endpoint.Evidence); err != nil {
			return out, err
		}
	}
	proto, err := os.ReadFile(filepath.Join(root, "service/user/rpc/user.proto"))
	if err != nil {
		return out, err
	}
	for _, method := range m.RPC {
		if !regexp.MustCompile(`\brpc\s+` + regexp.QuoteMeta(method) + `\s*\(`).Match(proto) {
			out.Missing = append(out.Missing, "RPC "+method)
		}
	}
	if err := evidence(root, m.RPCEvidence); err != nil {
		return out, err
	}
	return out, nil
}
