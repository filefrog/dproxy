// dpod — dproxy Proof of Deployment
//
// A cheerful little workload you can stand up behind dproxy to prove the
// stack is wired up end to end: that a route matched, TLS terminated at the
// edge, forwarded headers came through, and this very container answered.
//
// It serves one page and one JSON endpoint. Everything the page reports is
// derived from the actual request, so it is a real proof, not a mock.
package main

import (
	"encoding/json"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// Version is stamped at build time with -ldflags "-X main.Version=...".
var Version = "dev"

//go:embed web
var web embed.FS

var started = time.Now()

// greetings are picked at random, in the spirit of the 502 page's excuses —
// but these are the sound of a deploy that went right.
var greetings = []string{
	"i made it through the proxy in one piece — here is everything i saw on the way in.",
	"knock knock. it's your deployment. it works. you're welcome.",
	"routed, terminated, and forwarded — the holy trinity of 'it's plugged in'.",
	"the backend you ordered has arrived, fully assembled and in a good mood.",
	"i followed the labels, found the socket, and here i am. proof of life attached.",
	"a wild workload appears! it used Deploy. it was super effective.",
	"this is what a working edge looks like. frame it.",
	"all green on my end. if you can read this, the plumbing holds.",
	"reporting for duty from the far side of the reverse proxy.",
	"the stack is live and it knows how to reach you.",
}

// Check is a single proof-of-deployment assertion, derived from the request.
type Check struct {
	Key    string `json:"key"`
	Detail string `json:"detail"`
	State  string `json:"state"` // ok | warn | fail
}

// KV is a request header, as received.
type KV struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Report is the full JSON payload the page renders.
type Report struct {
	Verdict    string  `json:"verdict"` // pass | warn
	Greeting   string  `json:"greeting"`
	Route      string  `json:"route"`
	Scheme     string  `json:"scheme"`
	TLS        bool    `json:"tls"`
	Client     string  `json:"client"`
	Upstream   string  `json:"upstream"`
	Container  string  `json:"container"`
	Image      string  `json:"image"`
	Uptime     string  `json:"uptime"`
	UptimeSecs int     `json:"uptime_secs"`
	Version    string  `json:"version"`
	ServerTime string  `json:"server_time"`
	Checks     []Check `json:"checks"`
	Headers    []KV    `json:"headers"`
}

func main() {
	listen := envOr("DPOD_LISTEN", ":8080")

	mux := http.NewServeMux()
	mux.HandleFunc("/dpod.json", handleJSON)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintln(w, "ok")
	})
	pages, err := fs.Sub(web, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("/", http.FileServerFS(pages))

	log.Printf("dpod %s listening on %s", Version, listen)
	srv := &http.Server{
		Addr:              listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}

func handleJSON(w http.ResponseWriter, r *http.Request) {
	rep := build(r)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(rep)
}

func build(r *http.Request) Report {
	host := r.Host
	xff := r.Header.Get("X-Forwarded-For")
	xfp := r.Header.Get("X-Forwarded-Proto")
	xri := r.Header.Get("X-Real-IP")

	client := firstForwarded(xff)
	if client == "" {
		client = xri
	}
	if client == "" {
		client = hostOnly(r.RemoteAddr)
	}

	tls := strings.EqualFold(xfp, "https")
	scheme := "http"
	if tls {
		scheme = "https"
	}

	container, _ := os.Hostname()
	listen := envOr("DPOD_LISTEN", ":8080")
	port := strings.TrimPrefix(listen, ":")
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		port = listen[i+1:]
	}
	upstream := "127.0.0.1:" + port

	up := time.Since(started)

	// Build the proof checks. Each is something dpod can actually observe.
	checks := []Check{
		boolCheck("route resolved",
			host+" → :"+port, "no Host header — reached by IP?",
			looksRouted(host)),
		boolCheck("tls terminated",
			"https at the edge via X-Forwarded-Proto", "no X-Forwarded-Proto — is TLS on?",
			tls),
		boolCheck("forwarded-for",
			"client ip "+client+" preserved", "X-Forwarded-For missing",
			xff != ""),
		boolCheck("real-ip",
			"X-Real-IP: "+xri, "X-Real-IP missing",
			xri != ""),
		{Key: "upstream answered", Detail: container + " on :" + port, State: "ok"},
	}

	verdict := "pass"
	for _, c := range checks {
		if c.State != "ok" {
			verdict = "warn"
			break
		}
	}

	// Surface the handful of headers that matter for a proof of deployment.
	var headers []KV
	for _, name := range []string{"Host", "X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Forwarded-Port", "X-Real-IP", "User-Agent"} {
		v := r.Header.Get(name)
		if name == "Host" {
			v = r.Host
		}
		if v != "" {
			headers = append(headers, KV{Name: name, Value: v})
		}
	}

	return Report{
		Verdict:    verdict,
		Greeting:   greetings[rand.Intn(len(greetings))],
		Route:      host,
		Scheme:     scheme,
		TLS:        tls,
		Client:     client,
		Upstream:   upstream,
		Container:  container,
		Image:      envOr("DPOD_IMAGE", ""),
		Uptime:     humanDur(up),
		UptimeSecs: int(up.Seconds()),
		Version:    Version,
		ServerTime: time.Now().UTC().Format("2006-01-02 15:04:05 UTC"),
		Checks:     checks,
		Headers:    headers,
	}
}

func boolCheck(key, okDetail, failDetail string, ok bool) Check {
	if ok {
		return Check{Key: key, Detail: okDetail, State: "ok"}
	}
	return Check{Key: key, Detail: failDetail, State: "warn"}
}

// looksRouted reports whether the Host header looks like dproxy matched a
// named route (a hostname) rather than a bare IP or empty value.
func looksRouted(host string) bool {
	h := hostOnly(host)
	if h == "" {
		return false
	}
	if net.ParseIP(h) != nil {
		return false // reached by raw IP, not a route
	}
	return strings.Contains(h, ".")
}

func firstForwarded(xff string) string {
	if xff == "" {
		return ""
	}
	return strings.TrimSpace(strings.Split(xff, ",")[0])
}

func hostOnly(hostport string) string {
	if hostport == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

func humanDur(d time.Duration) string {
	d = d.Round(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
