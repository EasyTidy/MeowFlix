package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// firstRunConfig is written when the daemon starts without a config file. It
// is deliberately small: everything it omits inherits [Default] at parse
// time, and the values it does spell out must not come from the example file
// (an enabled server with a placeholder address fails validation and would
// leave the app in config_error on its very first start).
const firstRunConfig = `# MeowFlix 配置（首次运行自动生成）
# 其余项沿用内置默认值；在设置页保存后会写成完整配置。
# 完整注释示例见同目录的 meowflix.example.yaml。
server:
  # 首次运行不启用 Emby 投放；在设置页填写服务器地址与账号后再打开。
  enabled: false

players:
  cast: auto

ui:
  theme: dark_gold          # 界面风格：dark_gold 石墨色（默认）
  listen: 127.0.0.1:18096   # 设置页只监听本机回环地址
  language: auto            # auto 跟随系统 | zh 中文 | en English

nav:
  position: top             # 顶部导航（默认）

library:
  top_fade: true            # 顶部渐变（默认开启）
`

// devFirstRunConfig is the equivalent for an isolated development build: its
// own settings port and logo, and no auto-update that could replace it with a
// release.
const devFirstRunConfig = `# MeowFlix 开发配置（首次运行自动生成）
# 与正式安装隔离：独立端口、独立图标、不自动更新。
server:
  enabled: false

players:
  cast: auto

ui:
  theme: dark_gold
  listen: 127.0.0.1:18197   # 开发实例专用端口
  language: auto

nav:
  position: top

library:
  top_fade: true

tray:
  icon: dev                 # 开发版图标

update:
  enabled: false
`

// headlessFirstRunConfig is the first-run config for builds without the
// Flutter desktop shell. It keeps the loopback HTTP API on (CLI / MCP / local
// library stream bridge) but pins ui.shell to web so no shell is downloaded.
const headlessFirstRunConfig = `# MeowFlix 无桌面壳配置（首次运行自动生成）
# 手动编辑本文件，保存后自动生效（无需重启；播放中的改动会在播放结束后应用）。
# 完整注释示例见同目录的 meowflix.example.yaml。
server:
  # 首次运行不启用 Emby 投放；填写服务器地址与账号后再改成 true。
  enabled: false

ui:
  enabled: true             # 保留本机回环 HTTP API（CLI / MCP / Stream Bridge）
  listen: 127.0.0.1:18096   # 只监听本机回环地址
  shell: web                # 不使用 Flutter 桌面壳
  language: auto            # auto 跟随系统 | zh 中文 | en English

nav:
  position: top             # 顶部导航（默认）

library:
  top_fade: true            # 顶部渐变（默认开启）

tray:
  enabled: false            # 无桌面壳构建不显示托盘图标
`

// EnsureFile writes a first-run config to path when the file does not exist.
// An existing file is never touched. Callers log and continue with the
// built-in defaults when the write fails (for example a read-only install
// directory); the settings page can still repair the app in that case.
func EnsureFile(path string) error {
	_, err := EnsureDesktopFile(path, false)
	return err
}

// EnsureDevFile is EnsureFile with the isolated development defaults.
func EnsureDevFile(path string) error {
	_, err := EnsureDesktopFile(path, true)
	return err
}

// EnsureHeadlessFile is EnsureFile for builds without the Flutter desktop
// shell: the loopback API stays enabled and ui.shell is fixed to web.
func EnsureHeadlessFile(path string) error {
	_, err := ensure(path, headlessFirstRunConfig)
	return err
}

// EnsureDesktopFile reports creation only after a successful first write.
func EnsureDesktopFile(path string, dev bool) (bool, error) {
	if dev {
		return ensure(path, devFirstRunConfig)
	}
	return ensure(path, firstRunConfig)
}

func ensure(path, content string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return false, err
		}
	}
	err := writeFileAtomic(path, []byte(content))
	return err == nil, err
}
