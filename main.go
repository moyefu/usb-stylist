package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"usb-stylist/internal/launcher"
	"usb-stylist/internal/server"
	"usb-stylist/internal/winapi"
)

//go:embed web/*
var embeddedWeb embed.FS

func main() {
	rootFlag := flag.String("root", "", "target drive root (defaults to executable drive)")
	portFlag := flag.Int("port", 0, "HTTP listen port (0 = random free port)")
	tokenFlag := flag.String("token", "", "optional fixed session token (for testing)")
	noOpenFlag := flag.Bool("no-open", false, "do not launch browser/app window")
	flag.Parse()

	targetRoot := winapi.NormalizeDriveRoot(*rootFlag)
	webFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		panic(err)
	}

	addr := fmt.Sprintf("127.0.0.1:%d", *portFlag)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(err)
	}
	actualAddr := ln.Addr().String()

	srv := server.New(targetRoot, webFS, *tokenFlag)
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		_ = httpSrv.Serve(ln)
	}()

	url := fmt.Sprintf("http://%s/?token=%s", actualAddr, srv.Token())
	if *noOpenFlag {
		fmt.Printf("URL=%s\nTOKEN=%s\nROOT=%s\n", url, srv.Token(), targetRoot)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	var cleanup func() = func() {}
	if !*noOpenFlag {
		usedApp, cl := launcher.LaunchUI(url, nil)
		cleanup = cl
		// Watchdog: works for both fallback default browser AND Edge bootstrap processes
		// where the launcher parent PID may exit early while the window stays open.
		// Wait until at least one heartbeat arrives (up to 60s), then exit if silent for 20s.
		go func() {
			start := time.Now()
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				last, hasBeat := srv.LastHeartbeat()
				if !hasBeat {
					if usedApp {
						if time.Since(start) > 45*time.Second {
							srv.RequestShutdown()
							return
						}
					} else if time.Since(start) > 60*time.Second {
						srv.RequestShutdown()
						return
					}
					continue
				}
				if time.Since(last) > 20*time.Second {
					srv.RequestShutdown()
					return
				}
			}
		}()
	}

	select {
	case <-srv.ShutdownChan():
	case <-sigCh:
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
	cleanup()
}
