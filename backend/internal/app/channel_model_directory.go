package app

import (
	"fmt"
	"strconv"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type channelModelDirectoryGroup struct {
	category, displayName string
}

func directoryGroup(category, displayName, modelKey string) channelModelDirectoryGroup {
	return channelModelDirectoryGroup{
		category:    firstNonEmpty(category, "未分类"),
		displayName: firstNonEmpty(displayName, modelKey),
	}
}

func resolveChannelModelDirectory(repo *repository.Repository, pending []*model.ChannelModel) error {
	if len(pending) == 0 {
		return nil
	}
	used := make(map[channelModelDirectoryGroup]map[string]bool)
	ids := make([]string, 0, len(pending))
	var names []string
	for _, item := range pending {
		item.ChannelLabel = strings.TrimSpace(item.ChannelLabel)
		if len([]rune(item.ChannelLabel)) > 80 {
			return BadAuthRequest("渠道展示名不能超过 80 字")
		}
		group := directoryGroup(item.Category, item.DisplayName, item.ModelKey)
		if used[group] == nil {
			used[group] = make(map[string]bool)
			names = append(names, group.displayName)
		}
		ids = append(ids, item.ID)
	}
	existing, err := repo.ChannelModelDirectoryRowsForUpdate(ids, names)
	if err != nil {
		return err
	}
	for _, row := range existing {
		if labels := used[directoryGroup(row.Category, row.DisplayName, row.ModelKey)]; labels != nil {
			labels[firstNonEmpty(row.ChannelLabel, row.ChannelName)] = true
		}
	}
	for _, item := range pending {
		if item.ChannelLabel == "" {
			continue
		}
		group := directoryGroup(item.Category, item.DisplayName, item.ModelKey)
		if used[group][item.ChannelLabel] {
			return BadAuthRequest(fmt.Sprintf("分类「%s」下已存在模型「%s」和渠道名「%s」的配置，请修改渠道名以区分", group.category, group.displayName, item.ChannelLabel))
		}
		used[group][item.ChannelLabel] = true
	}
	next := make(map[channelModelDirectoryGroup]int)
	for _, item := range pending {
		if item.ChannelLabel != "" {
			continue
		}
		group := directoryGroup(item.Category, item.DisplayName, item.ModelKey)
		for {
			next[group]++
			label := "渠道" + strconv.Itoa(next[group])
			if !used[group][label] {
				item.ChannelLabel = label
				break
			}
		}
	}
	return nil
}
