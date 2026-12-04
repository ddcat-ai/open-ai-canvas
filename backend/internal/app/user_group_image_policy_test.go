package app

import (
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestUserGroupImagePolicyBoundariesAndNamespaces(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	group := &resolvedUserGroup{freeImagePromotion: &model.UserGroupFreeImagePromotion{LogicalModelIDs: []string{"logical"}, ChannelModelIDs: []string{"channel"}, StartsAt: start, EndsAt: end}}
	user := &userGroupAccess{userID: "user", group: group}
	for _, tc := range []struct {
		name             string
		access           *userGroupAccess
		logical, channel string
		at               time.Time
		active           bool
		next             *time.Time
	}{
		{"upcoming", user, "", "channel", start.Add(-time.Nanosecond), false, &start},
		{"start", user, "", "channel", start, true, &end},
		{"before end", user, "logical", "", end.Add(-time.Nanosecond), true, &end},
		{"end", user, "logical", "", end, false, nil},
		{"channel namespace", user, "channel", "", start, false, nil},
		{"logical namespace", user, "", "logical", start, false, nil},
		{"ambiguous", user, "logical", "channel", start, false, nil},
		{"other group", &userGroupAccess{userID: "other", group: &resolvedUserGroup{}}, "logical", "", start, false, nil},
		{"system", &userGroupAccess{group: group}, "logical", "", start, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			active, next := tc.access.imagePromotionAt(tc.logical, tc.channel, tc.at)
			if active != tc.active || (next == nil) != (tc.next == nil) || next != nil && !next.Equal(*tc.next) {
				t.Fatalf("got active=%v next=%v", active, next)
			}
		})
	}
}
