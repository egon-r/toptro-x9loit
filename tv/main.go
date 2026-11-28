// x9tv — the TV channel service for the TOPTRO X9, runs on the projector itself.
//
// One static binary, embedded web page. The stock browser's "Custom Web App"
// slot loads http://127.0.0.1:8090/ and everything else is between that page,
// this service and YouTube:
//
//	GET  /                tv/web (channel page, hls.js)
//	GET  /api/channels    tv/channels.json
//	POST /api/player      {"id": "<youtube video id>"} -> {"url": "<hls master>"}
//	GET  /api/alive       page heartbeat, drives autostart.go
//
// The page cannot ask YouTube for a live stream address itself: YouTube's
// player API answers 403 to any request carrying a foreign Origin header, and
// a browser always sends one. So this service makes that one request (as the
// ANDROID client, which returns an HLS master with muxed audio for live
// streams and needs no signature handling). The stream itself is then fetched
// by the projector's player directly from YouTube; nothing is proxied.
//
// Build for the device: tools/build-x9tv.sh. Run: x9tv [-addr 127.0.0.1:8090]
package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"time"
)

//go:embed web channels.json
var files embed.FS

// The stock firmware ships no CA bundle (/etc/ssl does not exist), so HTTPS to
// YouTube would fail to verify; carry Mozilla's roots (copied from the build host).
//
//go:embed cacert.pem
var caBundle []byte

const playerAPI = "https://www.youtube.com/youtubei/v1/player?prettyPrint=false"

var playerReq = struct {
	Context struct {
		Client struct {
			ClientName    string `json:"clientName"`
			ClientVersion string `json:"clientVersion"`
			HL            string `json:"hl"`
			GL            string `json:"gl"`
		} `json:"client"`
	} `json:"context"`
	VideoID      string `json:"videoId"`
	ContentCheck bool   `json:"contentCheckOk"`
	RacyCheck    bool   `json:"racyCheckOk"`
}{}

// The ANDROID client version yt-dlp ships; YouTube accepts older versions for long.
func init() {
	c := &playerReq.Context.Client
	c.ClientName, c.ClientVersion, c.HL, c.GL = "ANDROID", "20.10.38", "ja", "JP"
	playerReq.ContentCheck, playerReq.RacyCheck = true, true
}

// YouTube talks to this network over IPv4 only: its IPv6 range here gets
// flagged ("Sign in to confirm you're not a bot") while IPv4 does not.
var dialer = &net.Dialer{Timeout: 10 * time.Second}

var client = &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{
	TLSClientConfig: caTLSConfig(),
	DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp4", addr)
	},
}}

func caTLSConfig() *tls.Config {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caBundle) {
		log.Fatal("cacert.pem: no certificates parsed")
	}
	return &tls.Config{RootCAs: pool}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// resolve returns the HLS master URL of a live YouTube video.
func resolve(id string) (string, error) {
	playerReq.VideoID = id
	body, _ := json.Marshal(&playerReq)
	req, _ := http.NewRequest(http.MethodPost, playerAPI, bytes.NewReader(body))
	// YouTube rejects this API when an Origin header is present; send the
	// client's own User-Agent instead so it identifies as the ANDROID client.
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "com.google.android.youtube/"+playerReq.Context.Client.ClientVersion+" (Linux; U; Android 11) gzip")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("youtube unreachable: %w", err)
	}
	defer resp.Body.Close()
	var r struct {
		PlayabilityStatus struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"playabilityStatus"`
		StreamingData struct {
			HLSManifestURL string `json:"hlsManifestUrl"`
		} `json:"streamingData"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return "", fmt.Errorf("youtube answered %s", resp.Status)
	}
	if r.PlayabilityStatus.Status != "OK" {
		reason := r.PlayabilityStatus.Reason
		if reason == "" {
			reason = r.PlayabilityStatus.Status
		}
		return "", errors.New(reason)
	}
	if r.StreamingData.HLSManifestURL == "" {
		return "", errors.New("no live stream (not live, or no HLS offered)")
	}
	return r.StreamingData.HLSManifestURL, nil
}

func player(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if r.Method != http.MethodPost || json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in) != nil || in.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "expected {\"id\": \"<youtube video id>\"}"})
		return
	}
	log.Printf("resolve %s", in.ID)
	url, err := resolve(in.ID)
	if err != nil {
		log.Printf("resolve %s failed: %v", in.ID, err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("resolve %s ok", in.ID)
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

type channel struct {
	N    int    `json:"n"`
	Name string `json:"name"`
	Lang string `json:"lang"`          // JP / EN: main language of the channel
	ID   string `json:"id,omitempty"`  // youtube video id
	URL  string `json:"url,omitempty"` // plain HLS channels
}

var channels []channel

func loadChannels() {
	raw, err := files.ReadFile("channels.json")
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(raw, &channels); err != nil {
		log.Fatalf("channels.json: %v", err)
	}
	for i := range channels {
		channels[i].N = i + 1
	}
}

func main() {
	loadChannels()
	addr := flag.String("addr", "127.0.0.1:8090", "listen address")
	autostartFlag := flag.Bool("autostart", true, "launch the channel page at boot and on wake (see autostart.go)")
	flag.Parse()
	web, _ := fs.Sub(files, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServer(http.FS(web)))
	mux.HandleFunc("GET /api/channels", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, channels)
	})
	mux.HandleFunc("POST /api/player", player)
	if *autostartFlag {
		mux.HandleFunc("GET /api/alive", aliveHandler)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("x9tv on http://%s/", ln.Addr())
	if *autostartFlag {
		go autostart()
	}
	log.Fatal(http.Serve(ln, mux))
}
