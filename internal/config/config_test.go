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
