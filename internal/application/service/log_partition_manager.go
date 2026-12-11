package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"gorm.io/gorm"
)

// LogPartitionPolicy mirrors the log_partition_policies table (PG 000195 / SQLite 000099).
type LogPartitionPolicy struct {
	TableNameStr           string     `gorm:"column:table_name;primaryKey"`
	ArchiveTableName       string     `gorm:"column:archive_table_name"`
	PartitionInterval      string     `gorm:"column:partition_interval"`
	HotRetentionDays       int        `gorm:"column:hot_retention_days"`
	ArchiveRetentionMonths int        `gorm:"column:archive_retention_months"`
	Enabled                bool       `gorm:"column:enabled"`
	LastMaintainedAt       *time.Time `gorm:"column:last_maintained_at"`
	UpdatedAt              time.Time  `gorm:"column:updated_at"`
}

// TableName pins the GORM table name to the migration-defined table.
func (LogPartitionPolicy) TableName() string { return "log_partition_policies" }

// LogPartitionManager maintains PostgreSQL monthly RANGE partitions for archive
// log tables (pre-creating current and next month partitions and pruning expired
// monthly partitions via O(1) DROP TABLE). On SQLite (Lite mode), maintenance
// records policy timestamps safely as a no-op.
type LogPartitionManager struct {
	db    *gorm.DB
	nowFn func() time.Time
}

// NewLogPartitionManager constructs a LogPartitionManager.
func NewLogPartitionManager(db *gorm.DB) *LogPartitionManager {
	return &LogPartitionManager{
		db:    db,
		nowFn: time.Now,
	}
}

func (m *LogPartitionManager) nowUTC() time.Time {
	if m != nil && m.nowFn != nil {
		return m.nowFn().UTC()
	}
	return time.Now().UTC()
}

// EnsureUpcomingPartitions ensures current and next-month PostgreSQL archive partitions
// exist for every enabled policy with an archive_table_name, and drops partitions older
// than archive_retention_months. Returns the list of partition names ensured.
func (m *LogPartitionManager) EnsureUpcomingPartitions(ctx context.Context) ([]string, error) {
	if m == nil || m.db == nil {
		return nil, nil
	}
	var policies []LogPartitionPolicy
	if err := m.db.WithContext(ctx).Where("enabled = ?", true).Find(&policies).Error; err != nil {
		return nil, err
	}
	if len(policies) == 0 {
		return nil, nil
	}

	now := m.nowUTC()
	curMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	nextMonth := curMonth.AddDate(0, 1, 0)
	isPG := strings.EqualFold(m.db.Dialector.Name(), "postgres")

	var ensured []string
	for _, pol := range policies {
		archiveTbl := strings.TrimSpace(pol.ArchiveTableName)
		if isPG && archiveTbl != "" {
			for _, target := range []time.Time{curMonth, nextMonth} {
				var partName string
				if err := m.db.WithContext(ctx).Raw(
					"SELECT public.ensure_log_monthly_partition(?, ?::date)",
					archiveTbl,
					target.Format("2006-01-02"),
				).Scan(&partName).Error; err != nil {
					return ensured, fmt.Errorf("ensure partition %s (%s): %w", archiveTbl, target.Format("2006-01"), err)
				}
				if partName != "" {
					ensured = append(ensured, partName)
				}
			}
			dropOK := true
			if pol.ArchiveRetentionMonths > 0 {
				var dropped int
				if err := m.db.WithContext(ctx).Raw(
					"SELECT public.drop_expired_log_monthly_partitions(?, ?)",
					archiveTbl,
					pol.ArchiveRetentionMonths,
				).Scan(&dropped).Error; err != nil {
					dropOK = false
					logger.Warnf(ctx, "[log-partitions] drop expired partitions failed for %s: %v", archiveTbl, err)
				} else if dropped > 0 {
					logger.Infof(ctx, "[log-partitions] dropped %d expired monthly partitions for %s", dropped, archiveTbl)
				}
			}
			if !dropOK {
				continue
			}
		}
		if err := m.db.WithContext(ctx).
			Model(&LogPartitionPolicy{}).
			Where("table_name = ?", pol.TableNameStr).
			Updates(map[string]any{
				"last_maintained_at": now,
				"updated_at":         now,
			}).Error; err != nil {
			logger.Warnf(ctx, "[log-partitions] update last_maintained_at failed for %s: %v", pol.TableNameStr, err)
		}
	}
	return ensured, nil
}
