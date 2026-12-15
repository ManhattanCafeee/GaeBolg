// Package task
package task

import (
	"github.com/robfig/cron/v3"
)

var dispatchSchedulerStarted bool

func Sync() {
	Rate()
}

func Setup() {
	schedule := cron.New(cron.WithSeconds())
	schedule.AddFunc("0 0 0,12 * * ?", Rate)
	schedule.Start()
}
