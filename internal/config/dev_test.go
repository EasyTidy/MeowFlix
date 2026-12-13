package config

import "testing"

func TestApplyDevDefaults(t *testing.T) {
	c := Default()
	c.ApplyDevDefaults()
	if c.UI.Listen != DevUIListen {
		t.Errorf("ui.listen = %q, want %q", c.UI.Listen, DevUIListen)
	}
	if c.Tray.Icon != DevIconStyle {
		t.Errorf("tray.icon = %q, want %q", c.Tray.Icon, DevIconStyle)
	}
	if c.Update.Enabled {
		t.Error("dev builds must not auto-update over an installed release")
	}
}

func TestApplyDevDefaultsKeepsExplicitPortAndIcon(t *testing.T) {
	c := Default()
	c.UI.Listen = "127.0.0.1:19999"
	c.Tray.Icon = "line"
	c.ApplyDevDefaults()
	if c.UI.Listen != "127.0.0.1:19999" {
		t.Errorf("explicit ui.listen overwritten: %q", c.UI.Listen)
	}
	if c.Tray.Icon != "line" {
		t.Errorf("explicit tray.icon overwritten: %q", c.Tray.Icon)
	}
	if c.Update.Enabled {
		t.Error("dev builds must not auto-update")
	}
}
