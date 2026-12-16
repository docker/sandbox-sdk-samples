package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	sandbox "github.com/docker/sandbox-sdk/go"
)

type target struct {
	client *sandbox.Client
	err    error
}

func localTarget() target {
	var opts []sandbox.LocalOption
	if socket := os.Getenv("SANDBOXD_SOCKET"); socket != "" {
		opts = append(opts, sandbox.WithLocalSocketPath(socket))
	}
	client, err := sandbox.NewLocalClient(opts...)
	return target{client, err}
}

func cloudTarget() target {
	var auth sandbox.Auth
	token, user, pat := os.Getenv("DOCKER_API_TOKEN"), os.Getenv("DOCKER_API_USERNAME"), os.Getenv("DOCKER_API_PAT")
	switch {
	case token != "":
		auth = sandbox.TokenAuth(sandbox.StaticToken(token))
	case user != "" && pat != "":
		auth = sandbox.PATAuth(user, pat)
	case user != "" || pat != "":
		return target{err: errors.New("set both DOCKER_API_USERNAME and DOCKER_API_PAT")}
	default:
		return target{err: errors.New("Add Docker API credentials in Settings, or set DOCKER_API_USERNAME and DOCKER_API_PAT, to enable Cloud.")}
	}
	return newCloudTarget(auth)
}

func newCloudTarget(auth sandbox.Auth) target {
	var opts []sandbox.CloudOption
	api, hub := os.Getenv("DOCKER_API_BASE_URL"), os.Getenv("DOCKER_HUB_LOGIN_URL")
	if api != "" || hub != "" {
		if api == "" {
			api = "https://public-api.docker.com"
		}
		opts = append(opts, sandbox.WithCloudEndpoints(api, hub))
	}
	client, err := sandbox.NewCloudClient(auth, opts...)
	return target{client, err}
}

func main() {
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	port := flag.Int("port", 8042, "HTTP port")
	publish := flag.Bool("sandbox-port", false, "listen on all IPv4 interfaces for Docker Sandbox port publishing")
	state := flag.String("state", ".store.json", "wallet and sandbox state file")
	assets := flag.String("assets", "web/dist", "built frontend directory")
	catalog := flag.String("catalog", "catalog.json", "Docker Kit catalog file")
	flag.Parse()

	if _, err := os.Stat(filepath.Join(*assets, "index.html")); err != nil {
		return fmt.Errorf("build the storefront with npm ci and npm run build in web/: %w", err)
	}

	s, err := openStore(*state, *catalog, map[string]target{"local": localTarget(), "cloud": cloudTarget()})
	if err != nil {
		return err
	}
	bind := "127.0.0.1"
	if *publish {
		bind = "0.0.0.0"
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort(bind, fmt.Sprint(*port)))
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           loopbackOnly(listener.Addr().String(), s.routes(*assets)),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       time.Minute,
	}
	log.Printf("Sandbox Supply Co. is open at http://%s", listener.Addr())
	return srv.Serve(listener)
}

func loopbackOnly(address string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(address)
	loopback := net.JoinHostPort("127.0.0.1", port)
	localhost := net.JoinHostPort("localhost", port)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != loopback && r.Host != localhost {
			replyError(w, http.StatusForbidden, "Open the store using its loopback URL.")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
			replyError(w, http.StatusForbidden, "Open the store in its own browser tab.")
			return
		}
		if (r.Method == http.MethodPost || r.Method == http.MethodDelete) && r.Header.Get("X-Sandbox-Store") != "1" {
			replyError(w, http.StatusForbidden, "Send changes from the store interface.")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (s *store) routes(assets string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/store", s.snapshot)
	mux.HandleFunc("POST /api/settings/profile", s.updateProfile)
	mux.HandleFunc("POST /api/settings/cloud", s.updateCloud)
	mux.HandleFunc("DELETE /api/settings/cloud", s.removeCloud)
	mux.HandleFunc("POST /api/kits/{kit}/purchase", s.purchase)
	mux.HandleFunc("POST /api/kits/{kit}/runs/{target}", s.launch)
	mux.HandleFunc("DELETE /api/kits/{kit}/runs/{target}", s.release)
	mux.HandleFunc("GET /api/kits/{kit}/runs/{target}/terminal", s.terminal)
	mux.Handle("GET /", http.FileServer(http.Dir(assets)))
	return mux
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func replyError(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}

// Provisioning can outlive a tab or a local browser navigation.
func operationContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
}
