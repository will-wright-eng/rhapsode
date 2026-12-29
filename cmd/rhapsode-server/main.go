package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/will-wright-eng/rhapsode/internal/server"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:7337", "loopback IP and port")
	db := flag.String("db", "rhapsode.db", "SQLite database path")
	kinds := flag.String("kinds", "app,tool,infrastructure,research,content,experiment", "comma-separated project kinds")
	flag.Parse()
	listener, err := listen(*addr)
	if err != nil {
		log.Fatal(err)
	}
	host, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	s, err := server.Open(*db, host, strings.Split(*kinds, ","))
	if err != nil {
		log.Fatal(err)
	}
	srv := http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second}
	log.Printf("listening on %s", listener.Addr())
	log.Fatal(srv.Serve(listener))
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
