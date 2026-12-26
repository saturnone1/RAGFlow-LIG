package service

import (
	"context"
	"testing"

	"ragflow/internal/entity"
)

func TestDefaultUserTimezoneIsSeoul(t *testing.T) {
	if defaultUserTimezone != "UTC+9\tAsia/Seoul" {
		t.Fatalf("defaultUserTimezone = %q", defaultUserTimezone)
	}
}

func TestGetUserProfileTimezone(t *testing.T) {
	empty := ""
	saved := "UTC+8\tAsia/Shanghai"
	tests := []struct {
		name     string
		timezone *string
		want     string
	}{
		{"unset shows Seoul", nil, "UTC+9\tAsia/Seoul"},
		{"empty shows Seoul", &empty, "UTC+9\tAsia/Seoul"},
		{"saved value is kept", &saved, saved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := &entity.User{ID: "u1", Nickname: "alice", Email: "alice@example.com", Timezone: tt.timezone}
			profile := NewUserService().GetUserProfile(context.Background(), user)
			if profile["timezone"] != tt.want {
				t.Fatalf("timezone = %v, want %q", profile["timezone"], tt.want)
			}
		})
	}
}
