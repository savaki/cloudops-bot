package iot

import (
	"testing"
	"time"
)

func TestSessionStructure(t *testing.T) {
	now := time.Now().Unix()
	session := &Session{
		ChannelID:     "C123456",
		ConnectionID:  "conn-abc123",
		TaskArn:       "arn:aws:ecs:us-west-2:123456789012:task/cloudops/task123",
		ConnectedAt:   now,
		LastHeartbeat: now,
		TTL:           now + (SessionTTLDays * 24 * 60 * 60),
	}

	if session.ChannelID != "C123456" {
		t.Errorf("ChannelID = %s, want C123456", session.ChannelID)
	}

	if session.ConnectionID != "conn-abc123" {
		t.Errorf("ConnectionID = %s, want conn-abc123", session.ConnectionID)
	}

	if session.TaskArn != "arn:aws:ecs:us-west-2:123456789012:task/cloudops/task123" {
		t.Errorf("TaskArn mismatch")
	}

	if session.ConnectedAt != now {
		t.Errorf("ConnectedAt = %d, want %d", session.ConnectedAt, now)
	}

	if session.LastHeartbeat != now {
		t.Errorf("LastHeartbeat = %d, want %d", session.LastHeartbeat, now)
	}
}

func TestSessionTTLConstants(t *testing.T) {
	// SessionTTLDays should be 30
	if SessionTTLDays != 30 {
		t.Errorf("SessionTTLDays = %d, want 30", SessionTTLDays)
	}

	// HeartbeatStaleSeconds should be 60
	if HeartbeatStaleSeconds != 60 {
		t.Errorf("HeartbeatStaleSeconds = %d, want 60", HeartbeatStaleSeconds)
	}
}

func TestSessionTTLCalculation(t *testing.T) {
	now := time.Now().Unix()
	expectedTTL := now + (SessionTTLDays * 24 * 60 * 60)

	session := &Session{
		ChannelID:     "C123",
		ConnectedAt:   now,
		LastHeartbeat: now,
		TTL:           expectedTTL,
	}

	// TTL should be approximately 30 days from now
	ttlDuration := time.Duration(session.TTL-now) * time.Second
	expectedDuration := 30 * 24 * time.Hour

	if ttlDuration != expectedDuration {
		t.Errorf("TTL duration = %v, want %v", ttlDuration, expectedDuration)
	}
}

func TestSessionHeartbeatStaleness(t *testing.T) {
	tests := []struct {
		name          string
		lastHeartbeat int64
		now           int64
		wantStale     bool
	}{
		{
			name:          "fresh heartbeat",
			lastHeartbeat: 1000,
			now:           1030,
			wantStale:     false, // 30 seconds ago, within 60 second threshold
		},
		{
			name:          "exactly at threshold",
			lastHeartbeat: 1000,
			now:           1060,
			wantStale:     false, // exactly 60 seconds, not stale yet (> not >=)
		},
		{
			name:          "just over threshold",
			lastHeartbeat: 1000,
			now:           1061,
			wantStale:     true, // 61 seconds ago, stale
		},
		{
			name:          "very stale heartbeat",
			lastHeartbeat: 1000,
			now:           2000,
			wantStale:     true, // 1000 seconds ago, definitely stale
		},
		{
			name:          "current heartbeat",
			lastHeartbeat: 1000,
			now:           1000,
			wantStale:     false, // 0 seconds ago, not stale
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isStale := tt.now-tt.lastHeartbeat > HeartbeatStaleSeconds
			if isStale != tt.wantStale {
				t.Errorf("stale check = %v, want %v (diff = %d seconds)",
					isStale, tt.wantStale, tt.now-tt.lastHeartbeat)
			}
		})
	}
}

func TestSessionWithEmptyFields(t *testing.T) {
	session := &Session{
		ChannelID: "C123",
	}

	// Other fields should be zero values
	if session.ConnectionID != "" {
		t.Errorf("ConnectionID should be empty, got %s", session.ConnectionID)
	}

	if session.TaskArn != "" {
		t.Errorf("TaskArn should be empty, got %s", session.TaskArn)
	}

	if session.ConnectedAt != 0 {
		t.Errorf("ConnectedAt should be 0, got %d", session.ConnectedAt)
	}

	if session.LastHeartbeat != 0 {
		t.Errorf("LastHeartbeat should be 0, got %d", session.LastHeartbeat)
	}

	if session.TTL != 0 {
		t.Errorf("TTL should be 0, got %d", session.TTL)
	}
}

func TestSessionRepositoryTableName(t *testing.T) {
	// Test that the repository stores the table name correctly
	repo := &SessionRepository{
		tableName: "cloudops-iot-sessions-dev",
	}

	if repo.tableName != "cloudops-iot-sessions-dev" {
		t.Errorf("tableName = %s, want cloudops-iot-sessions-dev", repo.tableName)
	}
}

func TestSessionDynamoDBTags(t *testing.T) {
	// Verify the struct tags are correct for DynamoDB
	session := Session{
		ChannelID:     "C123",
		ConnectionID:  "conn-123",
		TaskArn:       "arn:aws:ecs:...",
		ConnectedAt:   1234567890,
		LastHeartbeat: 1234567890,
		TTL:           1234567890,
	}

	// These assertions verify the struct is properly defined
	// The actual DynamoDB marshaling is tested by the attributevalue package
	if session.ChannelID == "" {
		t.Error("ChannelID field should be accessible")
	}
}

func TestSessionTTLCalculationFromNow(t *testing.T) {
	// Test that a TTL calculated from now is approximately 30 days in the future
	now := time.Now().Unix()
	ttl := now + (SessionTTLDays * 24 * 60 * 60)

	// Convert back to check
	ttlTime := time.Unix(ttl, 0)
	nowTime := time.Unix(now, 0)

	diff := ttlTime.Sub(nowTime)
	expectedDiff := 30 * 24 * time.Hour

	if diff != expectedDiff {
		t.Errorf("TTL diff from now = %v, want %v", diff, expectedDiff)
	}
}
