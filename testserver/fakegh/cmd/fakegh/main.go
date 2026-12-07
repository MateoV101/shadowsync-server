package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/MateoV101/shadowsync-server/testserver/fakegh"
)

func main() {
	dir := flag.String("dir", "", "folder laid out as <repo>/<tag>/<files>")
	addr := flag.String("addr", "127.0.0.1:19480", "listen address")
	flag.Parse()
	g := fakegh.New()
	if err := g.LoadDir(*dir); err != nil {
		log.Fatal(err)
	}
	log.Printf("fake GitHub on http://%s serving %s", *addr, *dir)
	srv := &http.Server{Addr: *addr, Handler: g, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
