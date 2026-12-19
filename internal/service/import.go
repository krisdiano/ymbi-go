package service

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/krisdiano/ymbi-go/internal/domain"
	"github.com/krisdiano/ymbi-go/internal/module"
)

func (s *Service) Import(ctx context.Context, mode string, stream domain.Stream) (object, error) {
	if mode != "append" && mode != "overwrite" {
		return nil, domain.Invalid("导入方式错误。")
	}
	days := map[string]bool{}
	names := map[string]string{}
	var count, deleted int64
	var replaced int
	err := s.Store.Write(ctx, func(w domain.Writer) error {
		err := w.Stage(func(yield func(domain.Sale) error) error {
			return stream(func(v domain.Sale) error {
				count++
				if name, ok := names[v.ID]; ok && name != v.Name {
					return domain.Invalid("CSV 第 %d 条数据的商品 ID「%s」对应多个名称。", count, v.ID)
				}
				names[v.ID] = v.Name
				days[v.Day.Format(time.DateOnly)] = true
				return yield(v)
			})
		})
		if err != nil {
			return err
		}
		if count == 0 {
			return domain.Invalid("CSV 中没有可导入的数据。")
		}
		id, err := w.NameConflict()
		if err != nil {
			return err
		}
		if id != "" {
			return domain.Invalid("商品 ID「%s」名称与已有数据不一致，本次未写入任何数据。", id)
		}
		conflicts, n, err := w.ExistingDays()
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			if mode == "append" {
				return &domain.Error{Code: "DATE_CONFLICT", Message: "新增失败，以下日期已有数据，请改用覆盖模式。", Dates: conflicts}
			}
			if err = w.DeleteDays(); err != nil {
				return err
			}
			deleted = n
			replaced = len(conflicts)
		}
		return w.Append()
	})
	if err != nil {
		return nil, err
	}
	gaps := module.Missing(slices.Sorted(maps.Keys(days)))
	return object{
		"mode":             mode,
		"imported_days":    len(days),
		"imported_records": count,
		"replaced_days":    replaced,
		"deleted_records":  deleted,
		"missing_dates":    gaps,
		"completed_at":     time.Now().UTC(),
	}, nil
}
