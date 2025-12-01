package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/google/uuid"
	"github.com/savaki/cloudops-bot/pkg/bedrock"
	"github.com/savaki/cloudops-bot/pkg/channelname"
	appconfig "github.com/savaki/cloudops-bot/pkg/config"
	"github.com/savaki/cloudops-bot/pkg/dynamodb"
	"github.com/savaki/cloudops-bot/pkg/handler"
	"github.com/savaki/cloudops-bot/pkg/iot"
	"github.com/savaki/cloudops-bot/pkg/models"
	slackclient "github.com/savaki/cloudops-bot/pkg/slack"
	"github.com/savaki/cloudops-bot/pkg/stepfunctions"
	"github.com/slack-go/slack"
)

// Cached clients for Lambda warm starts
var (
	awsCfgOnce sync.Once
	awsCfg     aws.Config
	awsCfgErr  error

	iotClientOnce sync.Once
	iotClient     *iot.Client
	iotClientErr  error
)

// getAWSConfig returns a cached AWS config, initializing it on first call
func getAWSConfig(ctx context.Context) (aws.Config, error) {
	awsCfgOnce.Do(func() {
		awsCfg, awsCfgErr = config.LoadDefaultConfig(ctx)
	})
	return awsCfg, awsCfgErr
}

// getIoTClient returns a cached IoT client, initializing it on first call
func getIoTClient(ctx context.Context) (*iot.Client, error) {
	cfg, err := getAWSConfig(ctx)
	if err != nil {
		return nil, err
	}

	iotClientOnce.Do(func() {
		iotClient, iotClientErr = iot.NewClient(ctx, cfg)
	})
	return iotClient, iotClientErr
}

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

	// Handle message events (forward to existing conversation via MQTT)
	if slackEvent.Type == "event_callback" && slackEvent.Event.Type == "message" {
		if err := handleMessage(ctx, cfg, slackEvent.Event); err != nil {
			log.Printf("Failed to handle message: %v", err)
			// Don't return error - acknowledge to Slack anyway
		}
		return okResponse(map[string]bool{"ok": true}), nil
	}

	log.Printf("Ignoring event type: %s/%s", slackEvent.Type, slackEvent.Event.Type)
	return okResponse(map[string]bool{"ok": true}), nil
}

// handleMessage forwards follow-up messages to existing conversations via MQTT
func handleMessage(ctx context.Context, cfg *appconfig.Config, event models.SlackEventBody) error {
	// Skip bot messages to avoid infinite loops
	if event.BotID != "" {
		return nil
	}

	// Skip messages with subtypes (message_changed, message_deleted, etc.)
	if event.SubType != "" {
		return nil
	}

	// Skip empty messages
	if strings.TrimSpace(event.Text) == "" {
		return nil
	}

	log.Printf("Handling message from user %s in channel %s", event.User, event.Channel)

	// Get cached AWS config
	awsConfig, err := getAWSConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}

	// Look up conversation by channel ID
	ddbClient := dynamodb.NewClientWithConfig(awsConfig)
	convRepo := dynamodb.NewConversationRepository(ddbClient, cfg.ConversationsTable)

	conv, err := convRepo.GetByChannelID(ctx, event.Channel)
	if err != nil {
		return fmt.Errorf("get conversation: %w", err)
	}

	// Not a cloudops conversation channel - ignore
	if conv == nil {
		return nil
	}

	// Only forward messages for active conversations
	if conv.Status != models.StatusActive && conv.Status != models.StatusPending {
		log.Printf("Conversation %s is not active (status: %s), ignoring message", conv.ConversationID, conv.Status)
		return nil
	}

	// Get cached IoT client
	iotCli, err := getIoTClient(ctx)
	if err != nil {
		return fmt.Errorf("create IoT client: %w", err)
	}

	msg := &iot.Message{
		MessageID: uuid.New().String(),
		ChannelID: event.Channel,
		UserID:    event.User,
		Text:      event.Text,
	}

	if err := iotCli.PublishMessageNoRetain(ctx, cfg.Environment, event.Channel, msg); err != nil {
		return fmt.Errorf("publish message to IoT: %w", err)
	}

	log.Printf("Published follow-up message to IoT topic: cloudops/%s/%s/inbox", cfg.Environment, event.Channel)
	return nil
}

// handleAppMention spawns an ECS task to handle the conversation
func handleAppMention(ctx context.Context, cfg *appconfig.Config, event models.SlackEventBody) error {
	log.Printf("Handling app mention from user %s in channel %s", event.User, event.Channel)

	// Get cached AWS config
	awsConfig, err := getAWSConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}

	// Initialize clients
	slackClient := slackclient.NewClient(cfg.SlackBotToken)
	ddbClient := dynamodb.NewClientWithConfig(awsConfig)
	convRepo := dynamodb.NewConversationRepository(ddbClient, cfg.ConversationsTable)
	sfClient := stepfunctions.NewClient(awsConfig)
	bedrockClient := bedrock.NewClient(awsConfig)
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

	// Publish initial message to IoT Core MQTT
	// The ECS container will subscribe to this topic and receive the message
	iotCli, err := getIoTClient(ctx)
	if err != nil {
		log.Printf("Warning: failed to create IoT client: %v", err)
		// Don't fail - the container can still work without the initial message
	} else {
		msg := &iot.Message{
			MessageID: uuid.New().String(),
			ChannelID: newChannelID,
			UserID:    event.User,
			Text:      event.Text,
		}
		if err := iotCli.PublishMessage(ctx, cfg.Environment, newChannelID, msg); err != nil {
			log.Printf("Warning: failed to publish initial message to IoT: %v", err)
			// Don't fail - the container can recover by reading conversation history
		} else {
			log.Printf("Published initial message to IoT topic: cloudops/%s/%s/inbox", cfg.Environment, newChannelID)
		}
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
