// Command studio is the whole server: API, job queue and GUI.
package main

import (
	"context"
	"errors"
	"flag"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // so TZ works in any container

	"github.com/piwi3910/video-framework/internal/api"
	"github.com/piwi3910/video-framework/internal/backup"
	"github.com/piwi3910/video-framework/internal/pipeline"
	"github.com/piwi3910/video-framework/internal/queue"
	"github.com/piwi3910/video-framework/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("studio stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; there is no login, so keep it private")
	data := flag.String("data", "data", "folder for the database and all project files")
	web := flag.String("web", "web/dist", "folder with the built GUI")
	safe := flag.String("backup", "", "folder on another disk for a nightly copy of the database and all project files")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ln, err := net.Listen("tcp", *addr) // first, so a second copy can't touch the data of the one that is running
	if err != nil {
		return err
	}
	defer ln.Close()
	s, err := store.Open(*data)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Do(ctx, (*store.T).Seed); err != nil {
		return err
	}
	q := queue.New(s)
	p := pipeline.New(s, q)
	p.Backup = backup.New(s, *safe)
	if *safe != "" {
		go p.Backup.Nightly(ctx)
	}
	var gui fs.FS = os.DirFS(*web)
	srv := &http.Server{Handler: api.New(s, q, p, gui), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}

	qdone, fail := make(chan error, 1), make(chan error, 1)
	go func() { qdone <- q.Start(ctx) }()
	go p.Supervise(ctx, 0)
	go func() { fail <- srv.Serve(ln) }()
	slog.Info("studio is up", "url", "http://"+ln.Addr().String(), "data", *data)
	select {
	case err := <-fail:
		stop()
		<-qdone
		return err
	case err := <-qdone:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		<-qdone
	}
	end, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(end); errors.Is(err, context.DeadlineExceeded) {
		srv.Close() // open event streams never end by themselves
	}
	return nil
}
