// Command watchparty runs the watch-together server.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"watchparty/internal/api"
	"watchparty/internal/auth"
	"watchparty/internal/config"
	"watchparty/internal/library"
	"watchparty/internal/picker"
	"watchparty/internal/room"
	"watchparty/internal/rtc"
	"watchparty/internal/store"
	"watchparty/internal/tmdb"
	"watchparty/internal/transcode"
	"watchparty/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	au := auth.New(st, cfg.SecureCookies)
	if err := au.InitAdmin(ctx, cfg.AdminPassword); err != nil {
		return err
	}

	tm := &transcode.Manager{FFmpeg: cfg.FFmpeg, DataDir: cfg.DataDir, HWAccel: cfg.HWAccel, St: st, Log: log}
	if err := tm.Init(ctx); err != nil {
		return err
	}
	rm := room.New(st, tm, log)
	tm.OnProgress = rm.OnRenditionProgress
	tm.CacheMaxGB = rm.CacheMaxGB
	tm.MaxKbps = rm.MaxKbps

	var lk *rtc.LiveKit
	if cfg.LiveKitEnabled() {
		lk = rtc.New(cfg.LiveKitURL, cfg.LiveKitKey, cfg.LiveKitSecret)
		rm.OnKick = func(id int64) {
			c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := lk.RemoveParticipant(c, id); err != nil {
				log.Warn("remove from call", "session", id, "err", err)
			}
		}
		log.Info("video calls enabled", "livekit", cfg.LiveKitURL)
	} else {
		log.Info("video calls disabled (set LIVEKIT_URL, LIVEKIT_API_KEY, LIVEKIT_API_SECRET to enable)")
	}

	sc := library.NewScanner(cfg.MoviesDir, cfg.FFprobe, st, log)
	var (
		tmc      *tmdb.Client
		enricher *library.Enricher
	)
	if cfg.TMDBEnabled() {
		tmc = tmdb.New(cfg.TMDBAPIKey, cfg.TMDBReadToken, cfg.TMDBLanguage)
		enricher = library.NewEnricher(st, tmc, log)
		enricher.OnChange = rm.OnLibraryChange
		sc.OnChange = func() {
			rm.OnLibraryChange()
			enricher.Trigger()
		}
		log.Info("tmdb metadata enabled", "language", cfg.TMDBLanguage)
	} else {
		sc.OnChange = rm.OnLibraryChange
		log.Info("tmdb metadata disabled (set WP_TMDB_API_KEY or WP_TMDB_READ_TOKEN to enable)")
	}

	pool := &picker.Pool{Lib: st}
	if tmc != nil {
		pool.TMDB = tmc
	}
	rm.PickerPool = pool.Build

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	srv := &api.Server{Cfg: cfg, St: st, Auth: au, Room: rm, Scanner: sc, Enricher: enricher, TMDB: tmc, TM: tm, LK: lk, Log: log, Web: dist}

	go rm.Run(ctx)
	go sc.Run(ctx)
	if enricher != nil {
		go enricher.Run(ctx)
	}
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			st.PurgeExpiredSessions(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "public", cfg.PublicURL, "movies", cfg.MoviesDir)
		errc <- hs.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(sctx)
}
