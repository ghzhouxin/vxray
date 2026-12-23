package repository

import (
	"fmt"

	"gorm.io/gorm"
)

func PrepareIndexes(db *gorm.DB) error {
	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_nodes_latency_rank_latency_id ON nodes(latency_rank, latency, id)`,
		`CREATE INDEX IF NOT EXISTS idx_nodes_address_port ON nodes(address, port)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_level_id ON logs(level, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_logs_tag_id ON logs(tag, id DESC)`,
	}
	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("prepare index failed: %s: %w", stmt, err)
		}
	}
	return nil
}
