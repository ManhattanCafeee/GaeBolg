package db

// ModelHasRoles is the polymorphic association that links SysUser to roles.
type ModelHasRoles struct {
	RoleID    uint   `gorm:"column:role_id;primaryKey;comment:Role ID" json:"role_id"`
	ModelType string `gorm:"column:model_type;size:20;primaryKey;comment:Model type" json:"model_type"`
	ModelID   uint   `gorm:"column:model_id;primaryKey;comment:Model ID" json:"model_id"`
}

const (
	ModelTypeSysUser = "sys_user"
)
