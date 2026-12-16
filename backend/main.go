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
//	@description	Smart Store Project & Xiaohongshu Revenue/After-Sales Open API

//	@contact.name	API Support

//	@securityDefinitions.apikey	Bearer
//	@in							header
//	@name						Authorization
//	@description				Admin JWT token in format: Bearer <token>

//	@securityDefinitions.apikey	OpenAppKey
//	@in							header
//	@name						X-App-Key
//	@description				M2M Open API client app_key

//	@securityDefinitions.apikey	OpenTimestamp
//	@in							header
//	@name						X-Timestamp
//	@description				Unix timestamp in seconds (within allowed skew window)

//	@securityDefinitions.apikey	OpenNonce
//	@in							header
//	@name						X-Nonce
//	@description				Unique request nonce for replay protection

//	@securityDefinitions.apikey	OpenSignature
//	@in							header
//	@name						X-Signature
//	@description				Lowercase hex HMAC-SHA256(app_secret, "{METHOD}\n{PATH}\n{SORTED_QUERY}\n{TIMESTAMP}\n{NONCE}\n{BODY_SHA256}")

func main() {
	flag.Setup()
	vipers.Watch(conf.Reload, db.Reload)
	concur.Run(srv.Setup, task.Setup)
}
