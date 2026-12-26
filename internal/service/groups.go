package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"strings"

	"github.com/krisdiano/ymbi-go/internal/domain"
)

func channelInfo(ch domain.Channel) object {
	return object{"level1": nullable(ch.Primary), "level2": nullable(ch.Secondary)}
}

func (s *Service) Dimensions(ctx context.Context) (object, error) {
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return nil, err
	}
	unique := map[domain.Channel]bool{}
	for _, v := range dims {
		unique[v.Channel] = true
	}
	channels := make([]object, 0, len(unique))
	for _, ch := range slices.SortedFunc(maps.Keys(unique), channelOrder) {
		channels = append(channels, channelInfo(ch))
	}
	return object{"products": products(names(dims)), "channels": channels}, nil
}

func (s *Service) Groups(ctx context.Context) (object, error) {
	var groups []domain.Group
	err := s.Store.Read(ctx, func(r domain.Reader) error {
		var err error
		groups, err = r.Groups()
		return err
	})
	return object{"items": groups}, err
}

func (s *Service) SaveGroup(ctx context.Context, g domain.Group) (domain.Group, error) {
	dims, err := s.Store.Dimensions(ctx)
	if err != nil {
		return g, err
	}
	err = s.Store.Write(ctx, func(w domain.Writer) error {
		groups, err := w.Groups()
		if err != nil {
			return err
		}
		found := false
		available := map[domain.Product]bool{}
		assigned := map[domain.Product]bool{}
		for _, d := range dims {
			available[d.Product] = true
		}
		for _, other := range groups {
			if g.ID == other.ID {
				found = true
				for _, m := range other.Members {
					available[m] = true
				}
				continue
			}
			if g.Name == other.Name {
				return domain.Invalid("商品组名称已存在，请使用其他名称。")
			}
			for _, m := range other.Members {
				assigned[m] = true
			}
		}
		if g.ID != "" && !found {
			return domain.Invalid("商品组不存在。")
		}
		for _, m := range g.Members {
			if !available[m] {
				return domain.Invalid("商品 %s 不存在或重复。", m.ID)
			}
			if assigned[m] {
				return domain.Invalid("商品 %s 已属于其它商品组。", m.ID)
			}
			delete(available, m)
		}
		if g.ID == "" {
			var id [16]byte
			rand.Read(id[:])
			g.ID = hex.EncodeToString(id[:])
		}
		return w.SaveGroup(g)
	})
	return g, err
}

func (s *Service) ReorderGroups(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return domain.Invalid("请提交完整的商品组顺序。")
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return domain.Invalid("商品组 ID 不能为空或重复。")
		}
		seen[id] = true
	}
	return s.Store.Write(ctx, func(w domain.Writer) error {
		groups, err := w.Groups()
		if err != nil {
			return err
		}
		if len(groups) != len(ids) || slices.ContainsFunc(groups, func(g domain.Group) bool { return !seen[g.ID] }) {
			return domain.Fail("GROUP_LIST_CHANGED", "商品组列表已变化，请刷新后重新排序。")
		}
		return w.ReorderGroups(ids)
	})
}

func (s *Service) DeleteGroup(ctx context.Context, id, name string) error {
	return s.Store.Write(ctx, func(w domain.Writer) error {
		groups, err := w.Groups()
		if err != nil {
			return err
		}
		for _, g := range groups {
			if g.ID != id {
				continue
			}
			if g.Name != name {
				return domain.Fail("GROUP_LIST_CHANGED", "商品组名称已变更，请刷新后重新确认删除。")
			}
			if err := w.DeleteGroupTargets(id); err != nil {
				return err
			}
			return w.DeleteGroup(id)
		}
		return domain.Invalid("商品组不存在。")
	})
}
