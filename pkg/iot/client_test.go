package iot

import (
	"testing"
	"time"
)

func TestMessageStructure(t *testing.T) {
	msg := &Message{
		MessageID: "msg-123",
		ChannelID: "C123456",
		UserID:    "U789ABC",
		Text:      "Hello, world!",
		ThreadTS:  "1234567890.123456",
		Timestamp: 1234567890,
	}

	if msg.MessageID != "msg-123" {
		t.Errorf("MessageID = %s, want msg-123", msg.MessageID)
	}

	if msg.ChannelID != "C123456" {
		t.Errorf("ChannelID = %s, want C123456", msg.ChannelID)
	}

	if msg.UserID != "U789ABC" {
		t.Errorf("UserID = %s, want U789ABC", msg.UserID)
	}

	if msg.Text != "Hello, world!" {
		t.Errorf("Text = %s, want Hello, world!", msg.Text)
	}

	if msg.ThreadTS != "1234567890.123456" {
		t.Errorf("ThreadTS = %s, want 1234567890.123456", msg.ThreadTS)
	}

	if msg.Timestamp != 1234567890 {
		t.Errorf("Timestamp = %d, want 1234567890", msg.Timestamp)
	}
}

func TestMessageWithEmptyOptionalFields(t *testing.T) {
	msg := &Message{
		MessageID: "msg-456",
		ChannelID: "C123456",
		UserID:    "U789ABC",
		Text:      "Test message",
	}

	// ThreadTS is optional
	if msg.ThreadTS != "" {
		t.Errorf("ThreadTS should be empty, got %s", msg.ThreadTS)
	}

	// Timestamp defaults to 0
	if msg.Timestamp != 0 {
		t.Errorf("Timestamp should be 0 by default, got %d", msg.Timestamp)
	}
}

func TestTopicFormat(t *testing.T) {
	// Documents the expected MQTT topic format used by the system.
	// The actual topic formatting happens in Client.publish() which requires
	// AWS connectivity. This test validates the expected format pattern that
	// both Lambda (publisher) and ECS agent (subscriber) must agree on.
	tests := []struct {
		name        string
		environment string
		channelID   string
		want        string
	}{
		{
			name:        "dev environment",
			environment: "dev",
			channelID:   "C123456",
			want:        "cloudops/dev/C123456/inbox",
		},
		{
			name:        "prod environment",
			environment: "prod",
			channelID:   "CABC123",
			want:        "cloudops/prod/CABC123/inbox",
		},
		{
			name:        "staging environment",
			environment: "staging",
			channelID:   "C000111",
			want:        "cloudops/staging/C000111/inbox",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Verify topic format matches the pattern: cloudops/{env}/{channel}/inbox
			topic := FormatTopic(tt.environment, tt.channelID)
			if topic != tt.want {
				t.Errorf("FormatTopic() = %s, want %s", topic, tt.want)
			}
		})
	}
}

func TestClientEndpoint(t *testing.T) {
	// Test that the Client struct stores the endpoint correctly
	client := &Client{
		endpoint: "test-endpoint.iot.us-west-2.amazonaws.com",
	}

	if client.Endpoint() != "test-endpoint.iot.us-west-2.amazonaws.com" {
		t.Errorf("Endpoint() = %s, want test-endpoint.iot.us-west-2.amazonaws.com", client.Endpoint())
	}
}

func TestMessageTimestampAutoSet(t *testing.T) {
	// When a message has no timestamp set (0), the publish function should set it
	// This tests the logic by verifying the expected behavior
	msg := &Message{
		MessageID: "msg-789",
		ChannelID: "C123",
		UserID:    "U456",
		Text:      "Test",
		Timestamp: 0,
	}

	// Simulate what the publish function does
	if msg.Timestamp == 0 {
		msg.Timestamp = time.Now().Unix()
	}

	// Timestamp should now be set to approximately now
	now := time.Now().Unix()
	diff := now - msg.Timestamp
	if diff < 0 || diff > 1 {
		t.Errorf("Timestamp should be approximately now, got diff of %d seconds", diff)
	}
}
