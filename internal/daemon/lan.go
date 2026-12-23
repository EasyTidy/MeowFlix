package daemon

import (
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/agentclient"
	"github.com/EasyTidy/MeowFlix/internal/config"
	"github.com/EasyTidy/MeowFlix/internal/mcp"
	"github.com/EasyTidy/MeowFlix/internal/ui"
)

// configureLAN starts, stops or restarts the LAN listener to match cfg. It
// mirrors configureUI: any change to the section tears down and rebuilds.
func (d *Daemon) configureLAN(cfg config.AgentLANConfig) {
	if d.lanSrv != nil {
		d.stopLAN()
	}
	if !cfg.Enabled {
		return
	}
	if cfg.Listen == "" || cfg.Token == "" {
		d.log.Warn("agent LAN listener not started: listen and token are required")
		return
	}
	// The listener lives inside this process, so its tool caller reads our own
	// instance record; opening the session lazily also covers the window where
	// the LAN listener is up before the settings server has written the record.
	caller := agentclient.NewInProcessCaller(d.opts.ConfigPath)
	core := mcp.NewCore(caller)
	mcpHandler := mcp.HTTPHandler(core)
	opts := ui.LANOptions{
		Token:          cfg.Token,
		AllowPlayback:  cfg.AllowPlayback,
		AllowStream:    cfg.AllowStream,
		AllowWatchlog:  cfg.AllowWatchlog,
		AllowedOrigins: cfg.AllowedOrigins,
	}
	handler := ui.NewLANHandler(d, d.log, opts, mcpHandler)

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		d.log.Error("agent LAN listener failed to bind", slog.String("listen", cfg.Listen), slog.String("err", err.Error()))
		return
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	useTLS := cfg.TLSCert != "" && cfg.TLSKey != ""
	if !useTLS {
		d.log.Warn("agent LAN listener is running over plain HTTP; configure tls_cert/tls_key to encrypt traffic",
			slog.String("listen", cfg.Listen))
	}
	d.lanSrv = srv
	d.lanListen = cfg.Listen
	d.lanCaller = caller
	go func() {
		var serveErr error
		if useTLS {
			srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			serveErr = srv.ServeTLS(ln, cfg.TLSCert, cfg.TLSKey)
		} else {
			serveErr = srv.Serve(ln)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			d.log.Error("agent LAN listener stopped", slog.String("err", serveErr.Error()))
		}
	}()
	d.log.Info("agent LAN listener ready", slog.String("listen", cfg.Listen), slog.Bool("tls", useTLS))
}

// stopLAN shuts the LAN listener down and clears its bookkeeping.
func (d *Daemon) stopLAN() {
	if d.lanSrv == nil {
		return
	}
	_ = d.lanSrv.Close()
	d.lanSrv = nil
	d.lanListen = ""
	d.lanCaller = nil
}
