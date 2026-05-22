package repository

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

func IsDuplicated(err error) bool {
	return err != nil && strings.Contains(err.Error(), "Duplicate entry")
}
