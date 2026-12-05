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
	drafts := flag.Bool("drafts", false, "include drafts and templates for local preview")
	checkPublished := flag.String("check-published", "", "check whether this release minor has a published post")
	serve := flag.Bool("serve", false, "serve the generated site on a free loopback port")
	flag.Parse()

	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	log.SetFlags(0)
	dir := os.DirFS(*source)
	if *checkPublished != "" {
		published, err := announce.PublishedPost(dir, *checkPublished)
		if err != nil {
			log.Fatal(err)
		}
		if published {
			fmt.Println("published")
		} else {
			fmt.Println("unpublished")
		}
		return
	}
	if *output == "" {
		log.Fatal("--output is required")
	}
	if err := announce.WritePostSite(dir, *output, *drafts, time.Now()); err != nil {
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
