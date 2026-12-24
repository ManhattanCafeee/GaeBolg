// Package flag used to init command arguments
package flag

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/natholdallas/natools4go/ask"
	"github.com/natholdallas/natools4go/flags"
	"github.com/natholdallas/natools4go/orms"
)

func Setup() {
	flags.Run(conf.Flag.RstDB, RstDB)
	flags.Run(conf.Flag.Migration, Migration)
	flags.Run(conf.Flag.RootAdd, RootAdd)
	flags.Run(conf.Flag.XHSAuthCode != "", XHSAuthExchange)
	flags.Run(conf.Flag.XHSProbe != "", XHSProbe)
	flags.Run(conf.Flag.Sync, Sync)
	flags.Run(conf.Flag.HTTPAPITest, HTTPAPITest)
}

func RstDB() {
	fmt.Println("resetting database")
	orms.ResetDB(conf.App.DBName, "mysql", db.Dsn)
}

func Migration() {
	fmt.Println("migration database")
	db.Migration()
}

func RootAdd() {
	fmt.Println("add admin script")
	username := ask.Read[string]("username")
	password := ask.Read[string]("password")
	v := db.SysUser{Username: username, Password: password, Name: username}
	if err := db.Tx.Create(&v).Error; err != nil {
		fmt.Println(err)
		return
	}

	var role db.Role
	if db.Tx.Where("slug = ?", "super_admin").First(&role).Error == nil {
		if err := db.Tx.Create(&db.ModelHasRoles{
			RoleID:    role.ID,
			ModelType: db.ModelTypeSysUser,
			ModelID:   v.ID,
		}).Error; err != nil {
			fmt.Println("assign super_admin role failed:", err)
		}
	}

	fmt.Println("success")
}

func Sync() {
	fmt.Println("sync script")
	if err := task.Sync(); err != nil {
		fmt.Printf("sync failed: %v\n", err)
		os.Exit(1)
	}
}

func XHSAuthExchange() {
	fmt.Println("exchanging Xiaohongshu OAuth2 authorization code")
	rec, err := task.XHSExchangeAuthCode(conf.Flag.XHSAuthCode)
	if err != nil {
		fmt.Printf("xhs oauth exchange failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("xhs oauth success: seller_id=%s seller_name=%s access_expires=%s refresh_expires=%s\n",
		rec.SellerID,
		rec.SellerName,
		rec.AccessTokenExpiresAt.Format(time.RFC3339),
		rec.RefreshTokenExpiresAt.Format(time.RFC3339),
	)
}

func XHSProbe() {
	out, err := task.RunXHSProbe(conf.Flag.XHSProbe, conf.Flag.XHSProbeID, conf.Flag.SyncSeller)
	if err != nil {
		fmt.Printf("xhs probe failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(out)
}

func HTTPAPITest() {
	fmt.Println("running HTTP API integration test")

	baseURL := "http://127.0.0.1:" + conf.App.Port
	if waitForServer(baseURL, 1*time.Second) {
		fmt.Printf("Port %s is already in use — stop the running server first\n", conf.App.Port)
		os.Exit(1)
	}

	go srv.Setup()
	if !waitForServer(baseURL, 10*time.Second) {
		fmt.Println("server failed to start within timeout")
		os.Exit(1)
	}

	cmd := exec.Command("go", "test", "-v", "./tests/", "-timeout", "120s")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// waitForServer polls to probe whether the service is ready (originates from the removed mock package)
func waitForServer(url string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	hc := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		resp, err := hc.Get(url)
		if err == nil {
			resp.Body.Close()
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	return false
}
