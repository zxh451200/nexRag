package ragops

import (
	"context"

	"gorm.io/gorm"

	"nextrag--git/pkg/idgen"
)

// DeleteBatchJob 删除批量任务及其条目。
func (s *Service) DeleteBatchJob(ctx context.Context, id idgen.ID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("job_id = ?", int64(id)).Delete(&BatchItem{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", int64(id)).Delete(&BatchJob{}).Error
	})
}
