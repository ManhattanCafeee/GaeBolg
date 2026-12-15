// Package db — system user authentication and CRUD
package db

import (
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

func AuthSysUser(tx *gorm.DB, username, password string) (SysUser, error) {
	user, err := orms.First[SysUser](tx, "username = ?", username)
	if err != nil {
		return SysUser{}, err
	}
	if isBcrypt(user.Password) {
		if !CheckPassword(user.Password, password) {
			return SysUser{}, gorm.ErrRecordNotFound
		}
	} else {
		if user.Password != password {
			return SysUser{}, gorm.ErrRecordNotFound
		}
		hashed, err := HashPassword(password)
		if err != nil {
			return SysUser{}, err
		}
		tx.Model(&user).Update("password", hashed)
	}
	return user, nil
}

func GetSysUser(tx *gorm.DB, id any) (SysUser, error) {
	return orms.QE[SysUser](tx).First(id)
}

func SearchSysUsers(tx *gorm.DB, pgn orms.Pagination) (orms.Page[SysUser], error) {
	page, tx2 := orms.QE[SysUser](tx).Order("id desc").Paginate(pgn)
	return page, tx2.Error
}

func CreateSysUser(tx *gorm.DB, u *SysUser) error {
	return orms.Create(tx, u)
}

func UpdateSysUser(tx *gorm.DB, id any, updates map[string]any) error {
	return orms.UpdatesByID[SysUser](tx, id, updates)
}

func DeleteSysUser(tx *gorm.DB, id any) error {
	return orms.Delete[SysUser](tx, id)
}

func (u *SysUser) GetStoreIDs(tx *gorm.DB) ([]uint, error) {
	var stores []UserStore
	if err := tx.Where("user_id = ?", u.ID).Find(&stores).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, len(stores))
	for i, s := range stores {
		ids[i] = s.StoreID
	}
	return ids, nil
}

func (u *SysUser) SetStoreIDs(tx *gorm.DB, storeIDs []uint) error {
	return tx.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", u.ID).Delete(&UserStore{}).Error; err != nil {
			return err
		}
		for _, sid := range storeIDs {
			if sid == 0 {
				continue
			}
			if err := tx.Create(&UserStore{UserID: u.ID, StoreID: sid}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
