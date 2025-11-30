package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/savaki/cloudops-bot/pkg/bedrock"
	"github.com/savaki/cloudops-bot/pkg/channelname"
	appconfig "github.com/savaki/cloudops-bot/pkg/config"
	"github.com/savaki/cloudops-bot/pkg/dynamodb"
	"github.com/savaki/cloudops-bot/pkg/handler"
	"github.com/savaki/cloudops-bot/pkg/models"
	slackclient "github.com/savaki/cloudops-bot/pkg/slack"
	"github.com/savaki/cloudops-bot/pkg/stepfunctions"
	"github.com/slack-go/slack"
)

// Handler is the Lambda handler for Slack events
func Handler(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
	log.Printf("Received Slack event")

	// Parse Slack event first to check for URL verification
	var slackEvent models.SlackEventCallback
	if err := json.Unmarshal([]byte(request.Body), &slackEvent); err != nil {
		log.Printf("Failed to parse Slack event: %v", err)
		return badRequest("Invalid event format"), nil
	}

	// Handle URL verification challenge immediately (before config/signature validation)
	if slackEvent.Type == "url_verification" {
		log.Printf("Responding to Slack URL verification challenge")
		return events.APIGatewayProxyResponse{
			StatusCode: 200,
			Body:       fmt.Sprintf(`{"challenge":"%s"}`, slackEvent.Challenge),
			Headers:    map[string]string{"Content-Type": "application/json"},
		}, nil
	}

	// Load configuration
	cfg, err := appconfig.Load()
	if err != nil {
		return internalError("Failed to load config", err)
	}

	// Validate Lambda-specific configuration
	if err := cfg.ValidateLambda(); err != nil {
		return internalError("Invalid Lambda config", err)
	}

	// Validate Slack request signature (check both header cases for compatibility)
	timestamp := request.Headers["X-Slack-Request-Timestamp"]
	if timestamp == "" {
		timestamp = request.Headers["x-slack-request-timestamp"]
	}
	signature := request.Headers["X-Slack-Signature"]
	if signature == "" {
		signature = request.Headers["x-slack-signature"]
	}

	if !handler.ValidateSlackRequest(
		[]byte(request.Body),
		timestamp,
		signature,
		cfg.SlackSigningKey,
	) {
		log.Printf("Invalid Slack signature")
		return badRequest("Invalid signature"), nil
	}

	// Handle app mention events (spawn ECS task for conversation)
	if slackEvent.Type == "event_callback" && slackEvent.Event.Type == "app_mention" {
		if err := handleAppMention(ctx, cfg, slackEvent.Event); err != nil {
			log.Printf("Failed to handle app mention: %v", err)
			return internalError("Failed to process mention", err)
		}
		return okResponse(map[string]bool{"ok": true}), nil
	}

	log.Printf("Ignoring event type: %s", slackEvent.Type)
	return okResponse(map[string]bool{"ok": true}), nil
}

// handleAppMention spawns an ECS task to handle the conversation
func handleAppMention(ctx context.Context, cfg *appconfig.Config, event models.SlackEventBody) error {
	log.Printf("Handling app mention from user %s in channel %s", event.User, event.Channel)

	// Initialize AWS SDK
	awsCfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}

	// Initialize clients
	slackClient := slackclient.NewClient(cfg.SlackBotToken)
	ddbClient := dynamodb.NewClientWithConfig(awsCfg)
	convRepo := dynamodb.NewConversationRepository(ddbClient, cfg.ConversationsTable)
	sfClient := stepfunctions.NewClient(awsCfg)
	bedrockClient := bedrock.NewClient(awsCfg)
	channelGen := channelname.New(bedrockClient)

	// Create new conversation (initially with the source channel)
	conversation := models.NewConversation(event.Channel, event.User, event.Text)
	log.Printf("Created conversation: %s", conversation.ConversationID)

	// Generate a descriptive channel name using AI and create channel with unique name
	baseChannelName := channelGen.Generate(ctx, event.Text, conversation.ConversationID)
	channelName, newChannelID, err := createUniqueChannel(ctx, slackClient, baseChannelName)
	if err != nil {
		log.Printf("Failed to create channel: %v", err)
		slackClient.PostMessage(ctx, event.Channel, slack.MsgOptionText("❌ Failed to create conversation channel. Please try again.", false))
		return fmt.Errorf("create channel: %w", err)
	}
	log.Printf("Created new channel %s (%s)", channelName, newChannelID)

	// Invite the user to the new channel
	if err := slackClient.InviteUsersToConversation(ctx, newChannelID, event.User); err != nil {
		log.Printf("Warning: failed to invite user to channel: %v", err)
		// Continue anyway - the bot can still post
	}

	// Update conversation with the new channel ID
	conversation.ChannelID = newChannelID
	conversation.SourceChannelID = event.Channel // Store original channel for reference

	// Save to DynamoDB
	if err := convRepo.Save(ctx, conversation); err != nil {
		return fmt.Errorf("save conversation: %w", err)
	}
	log.Printf("Saved conversation to DynamoDB")

	// Post acknowledgment message to the NEW channel
	msg := "🚀 Starting CloudOps assistant... I'll respond in a moment."
	if _, err := slackClient.PostMessage(ctx, newChannelID, slack.MsgOptionText(msg, false)); err != nil {
		log.Printf("Warning: failed to post acknowledgment: %v", err)
	}

	// Also post a link to the new channel in the original channel
	linkMsg := fmt.Sprintf("👋 I've created a private channel <#%s> for this conversation.", newChannelID)
	if _, err := slackClient.PostMessage(ctx, event.Channel, slack.MsgOptionText(linkMsg, false)); err != nil {
		log.Printf("Warning: failed to post channel link: %v", err)
	}

	// Start Step Function execution (which will spawn ECS task)
	executionArn, err := sfClient.StartConversation(ctx, cfg.StepFunctionArn, conversation)
	if err != nil {
		// Try to notify user of failure
		slackClient.PostMessage(ctx, newChannelID, slack.MsgOptionText("❌ Failed to start assistant. Please try again.", false))
		return fmt.Errorf("start step function: %w", err)
	}
	log.Printf("Started Step Function execution: %s", executionArn)

	// Update conversation with execution ARN
	conversation.ExecutionArn = executionArn
	conversation.UpdateStatus(models.StatusPending)
	if err := convRepo.Save(ctx, conversation); err != nil {
		log.Printf("Warning: failed to update conversation with execution ARN: %v", err)
	}

	return nil
}

// internalError returns a 500 error response
func internalError(message string, err error) (events.APIGatewayProxyResponse, error) {
	log.Printf("ERROR: %s: %v", message, err)
	return events.APIGatewayProxyResponse{
		StatusCode: 500,
		Body:       fmt.Sprintf(`{"error":"%s"}`, message),
		Headers:    map[string]string{"Content-Type": "application/json"},
	}, nil
}

// badRequest returns a 400 error response
func badRequest(message string) events.APIGatewayProxyResponse {
	return events.APIGatewayProxyResponse{
		StatusCode: 400,
		Body:       fmt.Sprintf(`{"error":"%s"}`, message),
		Headers:    map[string]string{"Content-Type": "application/json"},
	}
}

// okResponse returns a successful response
func okResponse(body interface{}) events.APIGatewayProxyResponse {
	data, _ := json.Marshal(body)
	return events.APIGatewayProxyResponse{
		StatusCode: 200,
		Body:       string(data),
		Headers:    map[string]string{"Content-Type": "application/json"},
	}
}

// createUniqueChannel attempts to create a channel, appending -1, -2, etc. if name is taken
func createUniqueChannel(ctx context.Context, client *slackclient.Client, baseName string) (string, string, error) {
	// Try the base name first
	channelID, err := client.CreateConversation(ctx, baseName)
	if err == nil {
		return baseName, channelID, nil
	}

	// If not a "name_taken" error, return the error
	if !strings.Contains(err.Error(), "name_taken") {
		return "", "", err
	}

	// Try with numeric suffixes
	for i := 1; i <= 99; i++ {
		name := fmt.Sprintf("%s-%d", baseName, i)
		// Ensure we don't exceed Slack's 80 char limit
		if len(name) > 80 {
			name = fmt.Sprintf("%s-%d", baseName[:80-len(fmt.Sprintf("-%d", i))], i)
		}
		channelID, err := client.CreateConversation(ctx, name)
		if err == nil {
			return name, channelID, nil
		}
		if !strings.Contains(err.Error(), "name_taken") {
			return "", "", err
		}
	}

	return "", "", fmt.Errorf("could not create unique channel after 99 attempts")
}

func main() {
	lambda.Start(Handler)
}
