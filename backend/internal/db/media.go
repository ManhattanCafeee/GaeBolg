package db

import (
	"errors"
	"os"

	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/conf"

	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

// Media represents a media file.
type Media struct {
	orms.Model[uint]
	Filename     string `gorm:"column:filename;size:200;not null;unique;comment:File name" json:"filename"`
	OriginalName string `gorm:"column:original_name;size:255;comment:Original file name" json:"original_name"`
	FileSize     int64  `gorm:"column:file_size;default:0;comment:File size (bytes)" json:"file_size"`
	MimeType     string `gorm:"column:mime_type;size:100;comment:MIME type" json:"mime_type"`
	Key          string `gorm:"column:object_key;size:300;default:'';comment:OSS object key" json:"object_key,omitempty"`
	Preview      string `gorm:"-" json:"preview,omitempty"` // Computed response field (populated by handler: OSS signed URL or legacy /media/ path)
	Module       string `gorm:"-" json:"module,omitempty"`  // Computed response field (populated by handler: segment 2 of object_key; empty when outside the whitelist)
}

func (s *Media) AfterDelete(tx *gorm.DB) error {
	if s.Key != "" {
		// Physical deletion of the OSS object is done by the handler via client.OSSDelete
		return nil
	}
	if err := os.Remove(s.LocalPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Media) LocalPath() string {
	return conf.App.RMedia + "/" + s.Filename
}

func (s *Media) OpenFile() (*os.File, error) {
	return os.Open(s.LocalPath())
}

func DeleteMediaByFilename(tx *gorm.DB, filename string) error {
	var m Media
	if err := tx.Where("filename = ?", filename).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return tx.Delete(&m).Error
}

// DeleteMediaByKey deletes the media record by OSS object key (RecordNotFound is treated as success).
func DeleteMediaByKey(tx *gorm.DB, key string) error {
	var m Media
	if err := tx.Where("object_key = ?", key).First(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	return tx.Delete(&m).Error
}

func ListMedia(tx *gorm.DB, pgn orms.Pagination, keyword, module string) (orms.Page[Media], error) {
	q := orms.QE[Media](tx)
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("filename LIKE ? OR original_name LIKE ?", like, like)
	}
	if module != "" {
		// Prefix filtering can use the object_key index; module is validated against the whitelist by the handler
		q = q.Where("object_key LIKE ?", conf.App.OSSPrefix+"/"+module+"/%")
	}
	page, tx2 := q.Order("id desc").Paginate(pgn)
	return page, tx2.Error
}
