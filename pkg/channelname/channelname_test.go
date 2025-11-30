package channelname

import (
	"context"
	"errors"
	"testing"
)

func TestSanitize(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"lowercase", "EC2-Disk-Full", "ec2-disk-full"},
		{"spaces", "ec2 disk full", "ec2-disk-full"},
		{"special chars", "ec2@disk#full!", "ec2-disk-full"},
		{"multiple hyphens", "ec2--disk---full", "ec2-disk-full"},
		{"leading trailing hyphens", "---ec2-disk---", "ec2-disk"},
		{"long name", "this-is-a-very-long-channel-name-that-exceeds-the-maximum-allowed-length-for-slack", "this-is-a-very-long-channel-name-that-exceeds-the-maximum-al"},
		{"empty", "", ""},
		{"only special chars", "@#$%", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Sanitize(tt.input)
			if result != tt.expected {
				t.Errorf("Sanitize(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestFallback(t *testing.T) {
	tests := []struct {
		name           string
		conversationID string
		expected       string
	}{
		{"normal ID", "conv-01KBAZXGNWMB8P5ZF8VB6BPGQV", "cloudops-01kbazxgnwmb"},
		{"short ID", "conv-123", "cloudops-conv-123"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Fallback(tt.conversationID)
			if result != tt.expected {
				t.Errorf("Fallback(%q) = %q, want %q", tt.conversationID, result, tt.expected)
			}
		})
	}
}

type mockAIClient struct {
	name string
	err  error
}

func (m *mockAIClient) GenerateChannelName(ctx context.Context, question string) (string, error) {
	return m.name, m.err
}

func TestGenerate(t *testing.T) {
	ctx := context.Background()
	convID := "conv-01KBAZXGNWMB8P5ZF8VB6BPGQV"

	tests := []struct {
		name     string
		aiClient AIClient
		question string
		expected string
	}{
		{
			name:     "AI success",
			aiClient: &mockAIClient{name: "ec2-disk-full", err: nil},
			question: "why is my EC2 disk full?",
			expected: "cloudops-ec2-disk-full",
		},
		{
			name:     "AI failure",
			aiClient: &mockAIClient{name: "", err: errors.New("bedrock error")},
			question: "why is my EC2 disk full?",
			expected: "cloudops-01kbazxgnwmb",
		},
		{
			name:     "AI returns invalid name",
			aiClient: &mockAIClient{name: "@#", err: nil},
			question: "test",
			expected: "cloudops-01kbazxgnwmb",
		},
		{
			name:     "nil AI client",
			aiClient: nil,
			question: "test",
			expected: "cloudops-01kbazxgnwmb",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gen := New(tt.aiClient)
			result := gen.Generate(ctx, tt.question, convID)
			if result != tt.expected {
				t.Errorf("Generate() = %q, want %q", result, tt.expected)
			}
		})
	}
}
