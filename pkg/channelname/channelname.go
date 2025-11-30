package channelname

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
)

// Generator generates Slack channel names
type Generator struct {
	aiClient AIClient
}

// AIClient interface for AI-powered name generation
type AIClient interface {
	GenerateChannelName(ctx context.Context, question string) (string, error)
}

// New creates a new channel name generator
func New(aiClient AIClient) *Generator {
	return &Generator{aiClient: aiClient}
}

// Prefix is the channel name prefix
const Prefix = "cob"

// Generate creates a descriptive channel name using AI with fallback
func (g *Generator) Generate(ctx context.Context, question, conversationID string) string {
	// Try AI-generated name
	if g.aiClient != nil {
		name, err := g.aiClient.GenerateChannelName(ctx, question)
		if err != nil {
			log.Printf("AI channel name generation failed: %v, using fallback", err)
		} else {
			if sanitized := Sanitize(name); len(sanitized) >= 3 {
				return fmt.Sprintf("%s-%s", Prefix, sanitized)
			}
		}
	}

	// Fallback to ID-based name
	return Fallback(conversationID)
}

// Sanitize cleans up a channel name to meet Slack requirements
func Sanitize(name string) string {
	// Lowercase and trim
	name = strings.ToLower(strings.TrimSpace(name))

	// Only allow alphanumeric and hyphens
	re := regexp.MustCompile(`[^a-z0-9-]`)
	name = re.ReplaceAllString(name, "-")

	// Collapse multiple hyphens
	name = regexp.MustCompile(`-+`).ReplaceAllString(name, "-")

	// Trim leading/trailing hyphens
	name = strings.Trim(name, "-")

	// Max 60 chars (leaving room for "cloudops-" prefix)
	if len(name) > 60 {
		name = name[:60]
		name = strings.TrimRight(name, "-")
	}

	return name
}

// Fallback generates a fallback channel name from conversation ID
func Fallback(conversationID string) string {
	if len(conversationID) > 17 {
		return strings.ToLower(fmt.Sprintf("%s-%s", Prefix, conversationID[5:17]))
	}
	return strings.ToLower(fmt.Sprintf("%s-%s", Prefix, conversationID))
}
