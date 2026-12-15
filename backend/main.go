package main

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/flag"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/srv"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/task"

	"github.com/natholdallas/natools4go/concur"
	"github.com/natholdallas/natools4go/vipers"
)

//	@title			Web_Repo.Feat_ManhattanCafeee
//	@host			localhost:8000
//	@version		1.0
//	@description	Smart Store Project

//	@contact.name	API Support

func main() {
	flag.Setup()
	vipers.Watch(conf.Reload, db.Reload)
	concur.Run(srv.Setup, task.Setup)
}
