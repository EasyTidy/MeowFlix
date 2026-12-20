package daemon

import (
	"github.com/EasyTidy/MeowFlix/internal/i18n"
	"github.com/EasyTidy/MeowFlix/pkg/scrape"
)

func (d *Daemon) LocalSubtitlePref(itemID int64) (*scrape.SubtitlePref, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SubtitlePref(itemID)
}

func (d *Daemon) SaveLocalSubtitlePref(pref scrape.SubtitlePref) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SaveSubtitlePref(pref)
}

func (d *Daemon) LocalSeriesSubtitlePref(key string) (*scrape.SeriesSubtitlePref, error) {
	st := d.local.Load()
	if st == nil {
		return nil, i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SeriesSubtitlePref(key)
}

func (d *Daemon) SaveLocalSeriesSubtitlePref(pref scrape.SeriesSubtitlePref) error {
	st := d.local.Load()
	if st == nil {
		return i18n.Errorf(i18n.KeyLibraryLocalDisabled)
	}
	return st.SaveSeriesSubtitlePref(pref)
}
