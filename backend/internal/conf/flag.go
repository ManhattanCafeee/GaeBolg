package conf

import (
	"flag"
	"os"
	"strings"

	"github.com/natholdallas/natools4go/spew"
)

type FlagConf struct {
	ConfPath    string
	ConfType    string
	ConfName    string
	RootAdd     bool
	RstDB       bool
	Migration   bool
	Sync        bool
	HTTPAPITest bool

	// Xiaohongshu OAuth & sync CLI options
	XHSAuthCode string
	SyncTarget  string
	SyncMode    string
	SyncFrom    string
	SyncTo      string
	SyncSeller  string
}

// IsTestBinary reports whether the current process is a go test binary
// (go test passes -test.* flags; parsing the global flag set then fails on the unregistered -test.* flags).
func IsTestBinary() bool {
	for _, a := range os.Args[1:] {
		if strings.HasPrefix(a, "-test.") {
			return true
		}
	}
	return false
}

func LoadFlag() {
	flag.StringVar(&Flag.ConfPath, "conf", ".", "define config path")
	flag.StringVar(&Flag.ConfType, "type", "toml", "define config type")
	flag.StringVar(&Flag.ConfName, "confname", "conf", "define config name")
	flag.BoolVar(&Flag.RootAdd, "adminadd", false, "add admin")
	flag.BoolVar(&Flag.RstDB, "rstdb", false, "reset database, if exists will be clear to default")
	flag.BoolVar(&Flag.Migration, "migration", false, "run migration script")
	flag.BoolVar(&Flag.Sync, "sync", false, "sync data in database")
	flag.BoolVar(&Flag.HTTPAPITest, "httpTest", false, "run HTTP API integration test")
	flag.StringVar(&Flag.XHSAuthCode, "xhs-auth-code", "", "exchange Xiaohongshu OAuth2 authorization code for tokens")
	flag.StringVar(&Flag.SyncTarget, "sync-target", "all", "sync target: all | rate | xhs | dws")
	flag.StringVar(&Flag.SyncMode, "sync-mode", "inc", "xhs sync mode: inc | backfill | reconcile")
	flag.StringVar(&Flag.SyncFrom, "sync-from", "", "backfill start date (YYYY-MM-DD or RFC3339)")
	flag.StringVar(&Flag.SyncTo, "sync-to", "", "backfill end date (YYYY-MM-DD or RFC3339)")
	flag.StringVar(&Flag.SyncSeller, "sync-seller", "", "optional seller_id filter for xhs sync")
	if IsTestBinary() {
		return
	}
	flag.Parse()
	spew.JSON(Flag)
}
