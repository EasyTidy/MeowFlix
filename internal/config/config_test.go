package config

import "testing"

func TestLibraryAmbientValidate(t *testing.T) {
	for _, v := range []string{"", "follow", "dark", "light"} {
		if err := (LibraryConfig{Ambient: v}).Validate(); err != nil {
			t.Errorf("ambient %q: %v", v, err)
		}
	}
	if err := (LibraryConfig{Ambient: "sepia"}).Validate(); err == nil {
		t.Fatal("unknown ambient value accepted")
	}
}

func TestUIConfigLanguageValidate(t *testing.T) {
	valid := []string{"", "auto", "zh", "en", "ja", "zh-CN", "pt_BR", "ZH-hans"}
	for _, v := range valid {
		if err := (UIConfig{Language: v}).Validate(); err != nil {
			t.Errorf("language %q: %v", v, err)
		}
	}
	invalid := []string{"english", "z", "zh-", "zh--CN", "日本語"}
	for _, v := range invalid {
		if err := (UIConfig{Language: v}).Validate(); err == nil {
			t.Errorf("language %q accepted", v)
		}
	}
}

func TestUIConfigImageCache(t *testing.T) {
	// Missing key: Default() fills in one month, and an explicit 0 also means
	// "unspecified" so old configs keep working.
	if got := Default().UI; !got.ImageCache || got.ImageCacheDays != DefaultImageCacheDays {
		t.Fatalf("defaults = %+v, want image cache on and %d days", got, DefaultImageCacheDays)
	}
	for _, days := range []int{0, 1, 30, MaxImageCacheDays} {
		if err := (UIConfig{ImageCacheDays: days}).Validate(); err != nil {
			t.Errorf("days %d: %v", days, err)
		}
	}
	for _, days := range []int{-1, MaxImageCacheDays + 1} {
		if err := (UIConfig{ImageCacheDays: days}).Validate(); err == nil {
			t.Errorf("days %d accepted", days)
		}
	}
}
