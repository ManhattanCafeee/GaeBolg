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

	// Channel OAuth, sync & live diagnostic probe CLI options
	XHSAuthCode string
	XHSProbe    string
	XHSProbeID  string
	SyncTarget  string
	SyncChannel string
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
	flag.StringVar(&Flag.XHSProbe, "xhs-probe", "", "live XHS diagnostic probe: order | after_sale | product | categories | settlement | cps")
	flag.StringVar(&Flag.XHSProbeID, "xhs-probe-id", "", "target ID or YYYY-MM month for -xhs-probe")
	flag.StringVar(&Flag.SyncTarget, "sync-target", "all", "sync target: all | rate | xhs | private_site | dws | replay | xhs_product | xhs_settlement | xhs_cps")
	flag.StringVar(&Flag.SyncChannel, "sync-channel", "all", "channel for dws rebuild: all | xhs | private_site")
	flag.StringVar(&Flag.SyncMode, "sync-mode", "inc", "channel sync mode: inc | backfill | reconcile")
	flag.StringVar(&Flag.SyncFrom, "sync-from", "", "backfill start date (YYYY-MM-DD or RFC3339)")
	flag.StringVar(&Flag.SyncTo, "sync-to", "", "backfill end date (YYYY-MM-DD or RFC3339)")
	flag.StringVar(&Flag.SyncSeller, "sync-seller", "", "optional seller_id filter for channel sync")
	if IsTestBinary() {
		return
	}
	flag.Parse()
	spew.JSON(Flag)
}
