package db

import (
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

type StoreStatus string

const (
	StoreStatusNormal  StoreStatus = "normal"
	StoreStatusDisable StoreStatus = "disable"
)

// Store represents a store.
type Store struct {
	orms.Model[uint]
	Name    string         `gorm:"unique;column:name;size:50;comment:Name" json:"name"`
	Code    string         `gorm:"unique;column:code;size:50;comment:Code" json:"code"`
	Address string         `gorm:"column:address;size:100;comment:Address" json:"address"`
	Phone   string         `gorm:"column:phone;size:50;comment:Phone" json:"phone"`
	Status  StoreStatus    `gorm:"column:status;size:20;comment:Status" json:"status"`
	Attatch orms.Dict[any] `gorm:"column:attatch;type:json;comment:Extra info" json:"attatch"`
}

func GetStore(tx *gorm.DB, id any) (Store, error) {
	return orms.QE[Store](tx).First(id)
}

func ListStores(tx *gorm.DB) ([]Store, error) {
	return orms.QE[Store](tx).Order("id asc").Find()
}

func ListActiveStores(tx *gorm.DB) ([]Store, error) {
	return orms.QE[Store](tx).Where("status = ?", StoreStatusNormal).Order("id asc").Find()
}

func CreateStore(tx *gorm.DB, s *Store) error {
	return orms.Create(tx, s)
}

func UpdateStore(tx *gorm.DB, id any, updates map[string]any) error {
	return orms.UpdatesByID[Store](tx, id, updates)
}

func DeleteStore(tx *gorm.DB, id any) error {
	return orms.Delete[Store](tx, id)
}

func ToggleStoreStatus(tx *gorm.DB, id any, status StoreStatus) error {
	return orms.UpdatesByID[Store](tx, id, map[string]any{"status": status})
}

// CountStores returns the total number of stores.
func CountStores(tx *gorm.DB) (int64, error) {
	var count int64
	err := tx.Model(&Store{}).Count(&count).Error
	return count, err
}
