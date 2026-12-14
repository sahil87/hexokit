// Command whats-new validates release posts and generates their static site.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"hexokit/internal/announce"
)

// errUsage marks a usage failure the flag package has already reported; main
// exits 2 without printing a second diagnostic.
var errUsage = errors.New("usage")

func main() {
	log.SetFlags(0)
	err := run(os.Args[1:], os.Stdout)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return
	case errors.Is(err, errUsage):
		os.Exit(2)
	case err != nil:
		log.Fatal(err)
	}
}

// run parses the command's flags and performs one build or check. It returns
// errors instead of exiting so tests can drive every flag combination.
func run(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("whats-new", flag.ContinueOnError)
	source := flags.String("source", "../../docs/whats-new", "directory containing What's new posts")
	output := flags.String("output", "", "empty output directory")
	releasedThrough := flags.String("released-through", "", "released version whose minor bounds a public build (required unless --upcoming)")
	upcoming := flags.Bool("upcoming", false, "build a preview with every release post and the templates")
	checkPost := flags.String("check-post", "", "check whether this release minor has a post folder")
	serve := flags.Bool("serve", false, "serve the generated site on a free loopback port")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return errUsage
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return errUsage
	}
	dir := os.DirFS(*source)
	if *checkPost != "" {
		present, err := announce.PostExists(dir, *checkPost)
		if err != nil {
			return err
		}
		if present {
			fmt.Fprintln(stdout, "present")
		} else {
			fmt.Fprintln(stdout, "missing")
		}
		return nil
	}
	if *output == "" {
		return errors.New("--output is required")
	}
	if !*upcoming && *releasedThrough == "" {
		return errors.New("--released-through is required unless --upcoming is set")
	}
	options := announce.PostSiteOptions{Released: *releasedThrough, Upcoming: *upcoming}
	if err := announce.WritePostSite(dir, *output, options, time.Now()); err != nil {
		return err
	}
	if *serve {
		return servePreview(*output)
	}
	return nil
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
