// Package db — system user role bindings
package db

import (
	"log"

	"gorm.io/gorm"
)

func (u *SysUser) GetRoles(tx *gorm.DB) ([]Role, error) {
	return GetModelRoles(tx, ModelTypeSysUser, u.ID)
}

func (u *SysUser) SetRoles(tx *gorm.DB, roleIDs []uint) error {
	return SetModelRoles(tx, ModelTypeSysUser, u.ID, roleIDs)
}

func BatchModelRoles(tx *gorm.DB, modelType string, modelIDs []uint) map[uint][]Role {
	result := make(map[uint][]Role, len(modelIDs))
	if len(modelIDs) == 0 {
		return result
	}
	for _, id := range modelIDs {
		result[id] = nil
	}

	var assignments []struct {
		ModelID uint
		RoleID  uint
	}
	res := tx.Table("model_has_roles").
		Select("model_id, role_id").
		Where("model_type = ? AND model_id IN ?", modelType, modelIDs).
		Scan(&assignments)
	if res.Error != nil {
		log.Printf("[BatchModelRoles] scan assignments failed: %v", res.Error)
		return result
	}

	if len(assignments) == 0 {
		return result
	}

	roleIDs := make([]uint, 0, len(assignments))
	seen := make(map[uint]bool)
	for _, a := range assignments {
		if !seen[a.RoleID] {
			seen[a.RoleID] = true
			roleIDs = append(roleIDs, a.RoleID)
		}
	}

	var roles []Role
	res = tx.Preload("Permissions").Where("id IN ?", roleIDs).Find(&roles)
	if res.Error != nil {
		log.Printf("[BatchModelRoles] load roles failed: %v", res.Error)
		return result
	}
	roleMap := make(map[uint]Role, len(roles))
	for _, r := range roles {
		roleMap[r.ID] = r
	}

	for _, a := range assignments {
		if r, ok := roleMap[a.RoleID]; ok {
			result[a.ModelID] = append(result[a.ModelID], r)
		}
	}
	return result
}

func GetModelRoles(tx *gorm.DB, modelType string, modelID uint) ([]Role, error) {
	var roleIDs []uint
	if err := tx.Table("model_has_roles").
		Where("model_type = ? AND model_id = ?", modelType, modelID).
		Pluck("role_id", &roleIDs).Error; err != nil {
		return nil, err
	}
	if len(roleIDs) == 0 {
		return nil, nil
	}

	var roles []Role
	if err := tx.Preload("Permissions").
		Where("id IN ?", roleIDs).
		Find(&roles).Error; err != nil {
		return nil, err
	}
	return roles, nil
}

func SetModelRoles(tx *gorm.DB, modelType string, modelID uint, roleIDs []uint) error {
	return tx.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("model_type = ? AND model_id = ?", modelType, modelID).
			Delete(&ModelHasRoles{}).Error; err != nil {
			return err
		}
		for _, roleID := range roleIDs {
			if err := tx.Create(&ModelHasRoles{
				RoleID:    roleID,
				ModelType: modelType,
				ModelID:   modelID,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
