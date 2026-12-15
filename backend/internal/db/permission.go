package db

import "github.com/natholdallas/natools4go/orms"

// Permission represents a permission (atomic granularity).
type Permission struct {
	orms.Model[uint]
	Name        string `gorm:"column:name;size:50;comment:Display name" json:"name"`
	Slug        string `gorm:"column:slug;size:100;uniqueIndex;comment:Permission slug" json:"slug"`
	Group       string `gorm:"column:group;size:50;index;comment:Group" json:"group"`
	Description string `gorm:"column:description;size:255;comment:Description" json:"description"`
}
