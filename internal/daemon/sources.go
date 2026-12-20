package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
	"github.com/EasyTidy/MeowFlix/pkg/source"
)

var daemonSourceBridge = source.NewBridge(nil)

func (d *Daemon) MediaSources() ([]scrape.MediaSourceRow, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.MediaSources()
}

func (d *Daemon) SaveMediaSource(row scrape.MediaSourceRow) (int64, error) {
	st := d.local.Load()
	if st == nil {
		return 0, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SaveMediaSource(row)
}

func (d *Daemon) DeleteMediaSource(id int64) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.DeleteMediaSource(id)
}

func sourceFromRow(row scrape.MediaSourceRow) (source.Source, error) {
	var cfg source.Config
	if row.ConfigJSON != "" {
		if err := json.Unmarshal([]byte(row.ConfigJSON), &cfg); err != nil {
			return nil, fmt.Errorf("invalid source config: %w", err)
		}
	}
	if row.SecretJSON != "" && row.SecretJSON != "{}" {
		var secret map[string]string
		if err := json.Unmarshal([]byte(row.SecretJSON), &secret); err == nil {
			if v := secret["password"]; v != "" {
				cfg.Password = v
			}
			if v := secret["token"]; v != "" {
				cfg.Token = v
			}
		}
	}
	if cfg.Kind == "" {
		cfg.Kind = row.Kind
	}
	return source.New(cfg)
}

func (d *Daemon) TestMediaSource(ctx context.Context, row scrape.MediaSourceRow) error {
	src, err := sourceFromRow(row)
	if err != nil {
		return err
	}
	return src.Test(ctx)
}

func (d *Daemon) ServeSourceStream(w http.ResponseWriter, r *http.Request, token string) {
	daemonSourceBridge.Serve(w, r, token, func(id int64) (source.Source, error) {
		st := d.local.Load()
		if st == nil {
			return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
		}
		row, err := st.MediaSource(id)
		if err != nil || row == nil {
			return nil, fmt.Errorf("source %d not found", id)
		}
		return sourceFromRow(*row)
	})
}
