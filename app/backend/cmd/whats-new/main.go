// Command whats-new validates release posts and generates their static site.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"rk/internal/announce"
)

func main() {
	source := flag.String("source", "../../docs/whats-new", "directory containing What's new posts")
	output := flag.String("output", "", "empty output directory")
	releasedThrough := flag.String("released-through", "", "released version whose minor bounds a public build (required unless --upcoming)")
	upcoming := flag.Bool("upcoming", false, "build a preview with every release post and the templates")
	checkPost := flag.String("check-post", "", "check whether this release minor has a post folder")
	serve := flag.Bool("serve", false, "serve the generated site on a free loopback port")
	flag.Parse()

	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	log.SetFlags(0)
	dir := os.DirFS(*source)
	if *checkPost != "" {
		present, err := announce.PostExists(dir, *checkPost)
		if err != nil {
			log.Fatal(err)
		}
		if present {
			fmt.Println("present")
		} else {
			fmt.Println("missing")
		}
		return
	}
	if *output == "" {
		log.Fatal("--output is required")
	}
	if !*upcoming && *releasedThrough == "" {
		log.Fatal("--released-through is required unless --upcoming is set")
	}
	options := announce.PostSiteOptions{Released: *releasedThrough, Upcoming: *upcoming}
	if err := announce.WritePostSite(dir, *output, options, time.Now()); err != nil {
		log.Fatal(err)
	}
	if *serve {
		log.Fatal(servePreview(*output))
	}
}

func servePreview(directory string) error {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	baseURL := "http://" + listener.Addr().String() + "/"
	fmt.Printf("What's new preview: %s\n", baseURL)
	fmt.Printf("Start the dev app with VITE_WHATS_NEW_BASE=%s just dev\n", baseURL)
	files := http.FileServer(http.Dir(directory))
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Cache-Control", "no-store")
			files.ServeHTTP(w, r)
		}),
	}
	return server.Serve(listener)
}
