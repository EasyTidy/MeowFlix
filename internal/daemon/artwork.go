package daemon

import (
	"context"
	"log/slog"
	"time"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/internal/ui"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

// ScrapeArtwork queues a sidecar/remote artwork pass over the existing index.
func (d *Daemon) ScrapeArtwork() error {
	return d.queueArtwork(d.local.Load(), true)
}

func (d *Daemon) queueArtwork(st *scrape.Store, manual bool) error {
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	d.artworkMu.Lock()
	if d.artworkStatus.Running {
		if manual {
			d.artworkMu.Unlock()
			return i18n.Errorf(i18n.KeyScrapeAlreadyRunning)
		}
		// A scan may have added new rows after the worker took its snapshot.
		d.artworkPending, d.artworkStore = true, st
		d.artworkMu.Unlock()
		return nil
	}
	d.artworkStatus = ui.ArtworkStatus{Running: true, Finished: d.artworkStatus.Finished}
	d.artworkMu.Unlock()
	d.publishScrape()
	d.safeGo("artwork backfill", func() { d.runArtwork(st, manual) })
	return nil
}

func (d *Daemon) runArtwork(st *scrape.Store, manual bool) {
	defer func() {
		if failure := recover(); failure != nil {
			d.finishArtwork()
			panic(failure) // safeGo logs the panic
		}
	}()
	var lastProgress, lastPublish time.Time
	published := 0
	for {
		base := d.ctx
		if base == nil {
			base = context.Background()
		}
		m, matcherErr := d.newMatcher()
		ctx, cancel := context.WithTimeout(base, 20*time.Minute)
		p, err := scrape.FillMissingArtwork(ctx, st, m, manual, d.scrapeConfig().ReuseNFO, func(p scrape.ArtworkProgress) {
			d.artworkMu.Lock()
			d.artworkStatus.ArtworkProgress = p
			d.artworkMu.Unlock()
			if p.Updated > published && (p.Updated-published >= 20 || time.Since(lastPublish) >= 3*time.Second) {
				published, lastPublish = p.Updated, time.Now()
				d.publishLibrary()
			}
			if time.Since(lastProgress) >= time.Second {
				lastProgress = time.Now()
				d.publishScrape()
			}
		})
		cancel()
		if p.Updated > published {
			d.publishLibrary()
		}
		if err == nil {
			err = matcherErr
		}
		d.artworkMu.Lock()
		d.artworkStatus.ArtworkProgress = p
		if err != nil {
			d.artworkStatus.Error = err.Error()
			if d.log != nil {
				d.log.Warn("artwork backfill incomplete", slog.String("err", err.Error()), slog.Int("updated", p.Updated))
			}
		}
		if d.artworkPending && base.Err() == nil {
			st, manual = d.artworkStore, false
			d.artworkPending, d.artworkStore = false, nil
			d.artworkStatus = ui.ArtworkStatus{Running: true, Finished: d.artworkStatus.Finished}
			d.artworkMu.Unlock()
			published, lastProgress, lastPublish = 0, time.Time{}, time.Time{}
			continue
		}
		d.artworkStatus.Running = false
		d.artworkStatus.Finished++
		d.artworkPending, d.artworkStore = false, nil
		d.artworkMu.Unlock()
		d.publishScrape()
		return
	}
}

func (d *Daemon) finishArtwork() {
	d.artworkMu.Lock()
	d.artworkStatus.Running = false
	d.artworkStatus.Finished++
	d.artworkPending, d.artworkStore = false, nil
	d.artworkMu.Unlock()
	d.publishScrape()
}
