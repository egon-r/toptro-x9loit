package main

// autostart.go — brings the channel page up by itself, like a TV coming on.
//
// The stock home screen cannot be extended (its app list lives on the
// read-only system partition), and launching the page by remote takes several
// steps, so the service launches it. It uses the same command the home screen
// sends when an app icon is activated: mtk.webui.launcher.GAMSendCmd over the
// firmware's local websocket. Triggered at boot and whenever the projector
// wakes (its realtime clock jumped, or the websocket server came back), it
// keeps re-sending until the page reports in via GET /api/alive — the command
// is accepted long before the UI can act on it, and is silently ignored in
// some states. Once the page has reported in, nothing is sent again: leaving
// with Home is the viewer's decision.

import (
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"golang.org/x/net/websocket"
)

const (
	uiSocket = "ws://127.0.0.1:7681/mtk.webui.tvCmd?name="
	// What the home screen sends when an icon is activated: put the running
	// browser app in the background, then start the app. After a wake from
	// standby a plain start is ignored; the pair is what works.
	closeApp  = `{"jsonrpc":"2.0","id":1,"method":"mtk.webui.launcher.GAMSendCmd","params":{"dest":"wpf_browser","ack":"","cmd":"backgm","value":"[wpf_browser]"}}`
	startPage = `{"jsonrpc":"2.0","id":2,"method":"mtk.webui.launcher.GAMSendCmd","params":{"dest":"am","cmd":"start","value":"[wpf_browser,\"app=H5_FOR_CUST_APP_1\"]"}}`
	// The page heartbeats every 5s; older than this means it is not showing.
	pageGone = 8 * time.Second
)

var alive struct {
	sync.Mutex
	at time.Time
}

func aliveHandler(w http.ResponseWriter, r *http.Request) {
	alive.Lock()
	alive.at = time.Now()
	alive.Unlock()
	// ?k=<keyCode>: the last key the page saw, to tell "keys do not arrive"
	// from "the page is stuck" when the remote seems dead.
	if k := r.URL.Query().Get("k"); k != "" {
		lastKey.Lock()
		if k != lastKey.code {
			lastKey.code = k
			log.Printf("page: last key %s", k)
		}
		lastKey.Unlock()
	}
	w.WriteHeader(http.StatusNoContent)
}

var lastKey struct {
	sync.Mutex
	code string
}

func pageAlive() bool {
	alive.Lock()
	defer alive.Unlock()
	return time.Since(alive.at) < pageGone
}

// sendStart delivers the close+start pair once. An error means the firmware
// did not answer a command; it does that within a second when it will act on
// it, and stays silent otherwise (UI not up yet, or busy resuming).
func sendStart() error {
	c, err := websocket.Dial(uiSocket, "", "http://127.0.0.1/")
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	for _, cmd := range []string{closeApp, startPage} {
		if err := websocket.Message.Send(c, cmd); err != nil {
			return err
		}
		var reply string
		if err := websocket.Message.Receive(c, &reply); err != nil {
			return err
		}
	}
	return nil
}

// bringUp launches the page and waits for it, for as long as it takes: at
// boot the projector may sit in standby for hours before POWER is pressed.
func bringUp() {
	for !pageAlive() {
		if err := sendStart(); err != nil {
			log.Printf("autostart: launch command failed: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		log.Print("autostart: launch command sent")
		deadline := time.Now().Add(12 * time.Second)
		for time.Now().Before(deadline) && !pageAlive() {
			time.Sleep(500 * time.Millisecond)
		}
	}
	log.Print("autostart: channel page is up")
}

func autostart() {
	events := make(chan struct{}, 1)
	fire := func() {
		select {
		case events <- struct{}{}:
		default:
		}
	}
	// Boot, and any restart of the firmware's websocket server.
	go func() {
		for {
			c, err := websocket.Dial(uiSocket, "", "http://127.0.0.1/")
			if err != nil {
				time.Sleep(3 * time.Second)
				continue
			}
			fire()
			_, _ = io.Copy(io.Discard, c) // returns when the server goes away
			c.Close()
			time.Sleep(2 * time.Second)
		}
	}()
	// Wake from standby: the wall clock moves while the monotonic one does not.
	go func() {
		var mono, wall time.Time
		wasUp := false
		for now := range time.Tick(2 * time.Second) {
			if !mono.IsZero() && now.Round(0).Sub(wall)-now.Sub(mono) > 5*time.Second && wasUp {
				log.Print("autostart: woke from standby")
				fire()
			}
			mono, wall = now, now.Round(0)
			wasUp = true
		}
	}()
	fire()
	for range events {
		bringUp()
	}
}
