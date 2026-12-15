// Package conf used to configuration vars on runtime
package conf

import (
	"github.com/fsnotify/fsnotify"
)

var (
	Flag *FlagConf = new(FlagConf)
	App  *AppConf  = new(AppConf)
)

func init() {
	LoadFlag()
	if IsTestBinary() {
		// Test binaries do not read conf.toml (cwd usually has no config file; vipers would Fatal),
		// so tests set conf.App fields themselves.
		return
	}
	LoadApp()
}

func Reload(e fsnotify.Event) {
	LoadApp()
}
