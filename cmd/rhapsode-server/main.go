package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/paths"
	"github.com/will-wright-eng/rhapsode/internal/server"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:7337", "loopback IP and port")
	db := flag.String("db", "", "SQLite database path (default rhapsode.db in ~/.config/rhapsode)")
	kinds := flag.String("kinds", "app,tool,infrastructure,research,content,experiment", "comma-separated project kinds")
	flag.Parse()
	listener, err := listen(*addr)
	if err != nil {
		log.Fatal(err)
	}
	if *db == "" {
		if *db, err = defaultLedger(); err != nil {
			log.Fatal(err)
		}
	}
	host, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	tailnet, err := loadTailnet()
	if err != nil {
		log.Fatal(err)
	}
	s, err := server.Open(*db, host, strings.Split(*kinds, ","))
	if err != nil {
		log.Fatal(err)
	}
	s.Tailnet = tailnet
	srv := http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second}
	log.Printf("listening on %s", listener.Addr())
	if tailnet.Host != "" {
		log.Printf("accepting %s through tailscale serve as %s", tailnet.User, tailnet.Host)
	}
	log.Fatal(srv.Serve(listener))
}

func defaultLedger() (string, error) {
	dir, err := paths.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rhapsode.db"), os.MkdirAll(dir, 0700)
}

// A misspelt setting must stop the server, because ignoring it would leave access other than the owner intended.
func loadTailnet() (server.Tailnet, error) {
	var tailnet server.Tailnet
	dir, err := paths.Dir()
	if err != nil {
		return tailnet, err
	}
	path := filepath.Join(dir, "server.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return tailnet, nil
	}
	if err != nil {
		return tailnet, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&tailnet); err != nil {
		return tailnet, fmt.Errorf("%s: %w", path, err)
	}
	if (tailnet.Host == "") != (tailnet.User == "") {
		return tailnet, fmt.Errorf("%s: set both tailnet_host and tailnet_user", path)
	}
	return tailnet, nil
}

func listen(addr string) (net.Listener, error) {
	a, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		return nil, err
	}
	if !a.IP.IsLoopback() {
		return nil, &net.AddrError{Err: "loopback address required", Addr: addr}
	}
	return net.ListenTCP("tcp", a)
}
