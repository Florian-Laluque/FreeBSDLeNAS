package web

import (
	"net/http"
	"os/exec"
	"sort"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/nasctl"
)

type interfaceInfo struct {
	Name   string   `json:"name"`
	Status string   `json:"status,omitempty"`
	MAC    string   `json:"mac,omitempty"`
	IPv4   []string `json:"ipv4"`
	IPv6   []string `json:"ipv6"`
}

func listInterfaces() []interfaceInfo {
	out, err := exec.Command("ifconfig", "-l").Output()
	if err != nil {
		return []interfaceInfo{}
	}
	var res []interfaceInfo
	for _, name := range strings.Fields(string(out)) {
		info := interfaceInfo{Name: name, IPv4: []string{}, IPv6: []string{}}
		detail, err := exec.Command("ifconfig", name).Output()
		if err == nil {
			for _, line := range strings.Split(string(detail), "\n") {
				f := strings.Fields(line)
				if len(f) == 0 {
					continue
				}
				switch f[0] {
				case "ether":
					if len(f) > 1 {
						info.MAC = f[1]
					}
				case "status:":
					if len(f) > 1 {
						info.Status = f[1]
					}
				case "inet":
					if len(f) > 1 {
						info.IPv4 = append(info.IPv4, f[1])
					}
				case "inet6":
					if len(f) > 1 {
						info.IPv6 = append(info.IPv6, f[1])
					}
				}
			}
		}
		if info.Status == "" {
			info.Status = "unknown"
		}
		res = append(res, info)
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res
}

func parseNetwork(v values, base config.Network) config.Network {
	n := base
	n.Interface = strings.TrimSpace(v.Get("interface"))
	n.IPv4Mode = strings.TrimSpace(v.Get("ipv4_mode"))
	n.IPv4 = strings.TrimSpace(v.Get("ipv4"))
	n.Gateway = strings.TrimSpace(v.Get("gateway"))
	n.IPv6Mode = strings.TrimSpace(v.Get("ipv6_mode"))
	n.IPv6 = strings.TrimSpace(v.Get("ipv6"))
	n.IPv6Gateway = strings.TrimSpace(v.Get("ipv6_gateway"))
	n.DNS = v.Strings("dns")
	if n.DNS == nil {
		n.DNS = []string{}
	}
	n.PFExtra = strings.TrimSpace(v.Get("pf_extra"))
	return n
}

func apiNetworkGet(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := loadConfig(cfgPath)
		if err != nil {
			jsonError(w, err, http.StatusInternalServerError)
			return
		}
		writeJSON(w, c.Network)
	}
}

func apiNetworkPut(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.PostFormValue("_method") != "PUT" {
			apiFail(w, r, false, "/network", i18n.Errorf("utiliser _method=PUT depuis un formulaire"))
			return
		}
		v, isJSON, err := apiValues(r)
		if err != nil {
			apiFail(w, r, isJSON, "/network", err)
			return
		}
		c, err := loadConfig(cfgPath)
		if err != nil {
			apiFail(w, r, isJSON, "/network", err)
			return
		}
		c.Network = parseNetwork(v, c.Network)
		if err := config.Validate(c); err != nil {
			apiFail(w, r, isJSON, "/network", err)
			return
		}
		if err := saveConfig(cfgPath, c); err != nil {
			apiFail(w, r, isJSON, "/network", err)
			return
		}
		apiWrite(w, r, isJSON, "/network?result=saved", map[string]any{"network": "saved", "apply_required": true})
	}
}

func apiNetworkApply(cfgPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		isJSON := isJSONRequest(r)
		if !isJSON {
			if err := r.ParseForm(); err != nil {
				apiFail(w, r, false, "/network", err)
				return
			}
		}
		if err := nasctl.NetworkApply(cfgPath); err != nil {
			apiFail(w, r, isJSON, "/network", err)
			return
		}
		apiWrite(w, r, isJSON, "/network?result=applied", map[string]any{"network": "applied"})
	}
}

func apiNetworkInterfaces() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, listInterfaces())
	}
}

func registerNetworkAPI(mux *http.ServeMux, cfgPath string) {
	mux.HandleFunc("GET /api/v1/network", apiNetworkGet(cfgPath))
	for _, method := range []string{"PUT", "POST"} {
		mux.HandleFunc(method+" /api/v1/network", apiNetworkPut(cfgPath))
	}
	mux.HandleFunc("POST /api/v1/network/apply", apiNetworkApply(cfgPath))
	mux.HandleFunc("GET /api/v1/network/interfaces", apiNetworkInterfaces())
}
