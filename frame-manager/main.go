package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed all:frontend/dist
var webAssets embed.FS

func main() {
	address := flag.String("listen", "127.0.0.1:8787", "management address")
	iface := flag.String("interface", "", "network interface to bind to")
	album := flag.String("album", "/storage/emulated/0/Pictures/AquaFrame", "photo album")
	thumbDir := flag.String("thumbnail-cache", "", "persistent thumbnail directory (defaults to a hidden album subdirectory)")
	name := flag.String("name", "Aqua frame", "frame name")
	hashFile := flag.String("token-hash-file", "", "file containing the SHA-256 digest of the access key")
	allowedHost := flag.String("host", "", "additional hostname allowed in HTTP requests")
	certFile := flag.String("cert", "", "TLS certificate file")
	keyFile := flag.String("key", "", "TLS private key file")
	device := flag.Bool("android-service", false, "bind as root and serve as the Android shell user with shared storage access")
	recoverUploaders := flag.Bool("recover-stock-uploaders", false, "restore uploader credits for imported CloudPhotoFrame photos and exit")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *recoverUploaders {
		root, err := os.OpenRoot(*album)
		if err != nil {
			if os.IsNotExist(err) {
				return
			}
			log.Fatal(err)
		}
		defer root.Close()
		app := &manager{root: root}
		count, err := app.recoverLegacyUploaders(ctx)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("CloudPhotoFrame uploader credits restored: %d.\n", count)
		return
	}
	if (*certFile == "") != (*keyFile == "") || (*device && *certFile == "") {
		log.Fatal("the Android manager requires a TLS certificate and key")
	}
	playbackState := filepath.Join(filepath.Dir(*hashFile), "playback.json")
	listener, delegated, err := frameListener(ctx, *address, *iface, playbackState, *device)
	if err != nil {
		log.Fatal(err)
	}
	if delegated {
		return
	}
	defer listener.Close()

	hashData, err := os.ReadFile(*hashFile)
	if err != nil {
		log.Fatal("read the management access key digest: ", err)
	}
	hash, err := hex.DecodeString(strings.TrimSpace(string(hashData)))
	if err != nil || len(hash) != sha256.Size {
		log.Fatal("the access key file must contain a SHA-256 digest")
	}
	if err := os.MkdirAll(*album, 0755); err != nil {
		log.Fatal("open photo album: ", err)
	}
	root, err := os.OpenRoot(*album)
	if err != nil {
		log.Fatal(err)
	}
	defer root.Close()

	ui, err := fs.Sub(webAssets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	if *thumbDir == "" {
		*thumbDir = filepath.Join(*album, ".aqua-thumbnails")
	}
	app := &manager{root: root, name: *name, build: currentBuild(*device), thumbs: &thumbnailCache{dir: *thumbDir, slot: make(chan struct{}, 1)}}
	if *device {
		app.playback = &framePlayback{stateFile: playbackState}
		go app.runHomeAssistant(ctx)
	}
	mux := app.routes(ui)
	ip, port, err := net.SplitHostPort(*address)
	if err != nil {
		log.Fatal(err)
	}
	guard := accessGuard{hash: hash, host: *allowedHost, ip: ip, port: port, tls: *certFile != ""}
	server := &http.Server{
		Handler:           guard.wrap(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(deadline)
	}()
	log.Printf("serving %s at %s", *name, listener.Addr())
	if *certFile != "" {
		err = server.ServeTLS(listener, *certFile, *keyFile)
	} else {
		err = server.Serve(listener)
	}
	if err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

type accessGuard struct {
	hash           []byte
	host, ip, port string
	tls            bool
}

func (g accessGuard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, port := r.Host, ""
		if parsed, parsedPort, err := net.SplitHostPort(host); err == nil {
			host, port = parsed, parsedPort
		}
		defaultPort, scheme := "80", "http"
		if g.tls {
			defaultPort, scheme = "443", "https"
		}
		if port == "" {
			port = defaultPort
		}
		ip := g.ip
		if ip == "0.0.0.0" {
			if address, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
				ip, _, _ = net.SplitHostPort(address.String())
			}
		}
		if port != g.port || (!strings.EqualFold(host, ip) && (g.host == "" || !strings.EqualFold(host, g.host))) {
			http.Error(w, "Unknown frame address", http.StatusMisdirectedRequest)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		default:
			if origin := r.Header.Get("Origin"); origin != "" && origin != scheme+"://"+r.Host {
				http.Error(w, "Request origin does not match this frame", http.StatusForbidden)
				return
			}
		}

		user, password, basic := r.BasicAuth()
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if basic && user == "aqua" {
			token = password
		} else if !bearer {
			token = ""
		}
		digest := sha256.Sum256([]byte(token))
		if token == "" || subtle.ConstantTimeCompare(digest[:], g.hash) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Aqua Frame", charset="UTF-8"`)
			http.Error(w, "An Aqua frame access key is required", http.StatusUnauthorized)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
		next.ServeHTTP(w, r)
	})
}

func regularListener(ctx context.Context, address, iface string, device bool) (net.Listener, bool, error) {
	if iface != "" || device {
		return nil, false, fmt.Errorf("interface binding and Android privilege separation require Linux")
	}
	var cfg net.ListenConfig
	listener, err := cfg.Listen(ctx, "tcp", address)
	return listener, false, err
}
