package db

// UserStore is the user-store many-to-many association table.
type UserStore struct {
	UserID  uint `gorm:"primaryKey;column:user_id"`
	StoreID uint `gorm:"primaryKey;column:store_id;index"`
}

func (UserStore) TableName() string { return "user_stores" }
