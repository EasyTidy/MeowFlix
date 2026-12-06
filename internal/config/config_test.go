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
