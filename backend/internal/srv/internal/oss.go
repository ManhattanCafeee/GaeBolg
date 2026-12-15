// Package internal
package internal

import (
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/client"
	"github.com/ManhattanCafeee/Web_Repo.Feat_ManhattanCafeee/internal/db"

	"github.com/gofiber/fiber/v3/log"
	"github.com/natholdallas/natools4go/orms"
	"gorm.io/gorm"
)

// SignAttatchImages is the unified read-side exit: re-signs attatch.images[].url (forwards to the client implementation).
func SignAttatchImages(d orms.Dict[any]) orms.Dict[any] {
	return client.SignAttatchImages(d)
}

// NormalizeAttatchImages is the unified write-side entry: normalizes attatch.images[].url to an object key (forwards to the client implementation).
func NormalizeAttatchImages(d orms.Dict[any]) orms.Dict[any] {
	return client.NormalizeAttatchImages(d)
}

// NormalizeImageURL is the unified write-side entry: signed URL/bare URL → object key (forwards to the client implementation).
func NormalizeImageURL(v string) string {
	return client.NormalizeImageURL(v)
}

// DeleteAttatchImageDiff compares the key difference of images[].url between old and new attatch:
// removed images physically delete the OSS object and clean up media records (object deletion failure is only logged and does not block the transaction; DB deletion failure returns an error and rolls back).
// Only this-bucket keys are handled (/media/ and external links are not deleted).
func DeleteAttatchImageDiff(tx *gorm.DB, old, next orms.Dict[any]) error {
	keep := client.ImageKeys(next)
	for k := range client.ImageKeys(old) {
		if _, ok := keep[k]; ok {
			continue
		}
		if err := client.OSSDelete(k); err != nil {
			log.Errorf("[OSS] delete removed attachment failed (key=%s): %v", k, err)
		}
		if err := db.DeleteMediaByKey(tx, k); err != nil {
			return err
		}
	}
	return nil
}
