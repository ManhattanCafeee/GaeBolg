package db

import (
	"log"

	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SystemConfig struct {
	orms.Model[uint]
	Key   string `gorm:"uniqueIndex;column:config_key;size:100;not null;comment:Config key" json:"config_key"`
	Value string `gorm:"column:config_value;size:500;not null;comment:Config value" json:"config_value"`
	Note  string `gorm:"column:note;size:255;comment:Remark" json:"note"`
}

func (SystemConfig) TableName() string { return "system_configs" }

func GetSystemConfig(tx *gorm.DB, key, defaultVal string) string {
	var cfg SystemConfig
	if err := tx.Where("config_key = ?", key).First(&cfg).Error; err != nil {
		return defaultVal
	}
	return cfg.Value
}

func SetSystemConfig(tx *gorm.DB, key, value, note string) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "config_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"config_value", "note", "updated_at"}),
	}).Create(&SystemConfig{Key: key, Value: value, Note: note}).Error
}

func SetSystemConfigIfNotExists(tx *gorm.DB, key, value, note string) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "config_key"}},
		DoNothing: true,
	}).Create(&SystemConfig{Key: key, Value: value, Note: note}).Error
}

func ListSystemConfigs(tx *gorm.DB) ([]SystemConfig, error) {
	return orms.QM[SystemConfig, SystemConfig](tx).Order("id asc").Find()
}

func SeedSystemConfigs() {
	if err := SetSystemConfigIfNotExists(Tx, "sidebar.hidden", "", "Sidebar hidden menu item IDs, comma-separated"); err != nil {
		log.Printf("[seed] system_configs: %v", err)
	}
	if err := SetSystemConfigIfNotExists(Tx, "sidebar.order", "", "Sidebar group ordering, JSON array, e.g. [\"Home\",\"System Settings\"]"); err != nil {
		log.Printf("[seed] system_configs: %v", err)
	}
}
