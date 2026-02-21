package database

import (
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Open は PostgreSQL に接続し *gorm.DB を返す。
//
// Example:
//
//	db, err := database.Open("postgres://broker:broker@localhost:5432/broker_db?sslmode=disable")
//	if err != nil {
//	    log.Fatal(err)
//	}
func Open(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return db, nil
}
