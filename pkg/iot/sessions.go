package iot

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// SessionTTLDays is the TTL for IoT sessions (30 days)
	SessionTTLDays = 30
	// HeartbeatStaleSeconds is the threshold for considering a session stale
	HeartbeatStaleSeconds = 60
)

// Session represents an active IoT session for a channel
type Session struct {
	ChannelID     string `dynamodbav:"channel_id"`
	ConnectionID  string `dynamodbav:"connection_id"`
	TaskArn       string `dynamodbav:"task_arn"`
	ConnectedAt   int64  `dynamodbav:"connected_at"`
	LastHeartbeat int64  `dynamodbav:"last_heartbeat"`
	TTL           int64  `dynamodbav:"ttl"`
}

// SessionRepository manages IoT sessions in DynamoDB
type SessionRepository struct {
	client    *dynamodb.Client
	tableName string
}

// NewSessionRepository creates a new session repository
func NewSessionRepository(cfg aws.Config, tableName string) *SessionRepository {
	return &SessionRepository{
		client:    dynamodb.NewFromConfig(cfg),
		tableName: tableName,
	}
}

// GetSession retrieves a session by channel ID
func (r *SessionRepository) GetSession(ctx context.Context, channelID string) (*Session, error) {
	result, err := r.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"channel_id": &types.AttributeValueMemberS{Value: channelID},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("get session: %w", err)
	}

	if result.Item == nil {
		return nil, nil // Session not found
	}

	var session Session
	if err := attributevalue.UnmarshalMap(result.Item, &session); err != nil {
		return nil, fmt.Errorf("unmarshal session: %w", err)
	}

	return &session, nil
}

// IsActive checks if a session is active (exists and has recent heartbeat)
func (r *SessionRepository) IsActive(ctx context.Context, channelID string) (bool, error) {
	session, err := r.GetSession(ctx, channelID)
	if err != nil {
		return false, err
	}

	if session == nil {
		return false, nil
	}

	// Check if heartbeat is recent (within threshold)
	now := time.Now().Unix()
	if now-session.LastHeartbeat > HeartbeatStaleSeconds {
		return false, nil
	}

	return true, nil
}

// SaveSession saves or updates a session
func (r *SessionRepository) SaveSession(ctx context.Context, session *Session) error {
	// Set TTL if not set
	if session.TTL == 0 {
		session.TTL = time.Now().Unix() + (SessionTTLDays * 24 * 60 * 60)
	}

	item, err := attributevalue.MarshalMap(session)
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}

	_, err = r.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(r.tableName),
		Item:      item,
	})
	if err != nil {
		return fmt.Errorf("put session: %w", err)
	}

	return nil
}

// UpdateHeartbeat updates the last heartbeat timestamp for a session
func (r *SessionRepository) UpdateHeartbeat(ctx context.Context, channelID string) error {
	now := time.Now().Unix()
	ttl := now + (SessionTTLDays * 24 * 60 * 60)

	_, err := r.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"channel_id": &types.AttributeValueMemberS{Value: channelID},
		},
		UpdateExpression: aws.String("SET last_heartbeat = :now, #ttl = :ttl"),
		ExpressionAttributeNames: map[string]string{
			"#ttl": "ttl",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", now)},
			":ttl": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", ttl)},
		},
	})
	if err != nil {
		return fmt.Errorf("update heartbeat: %w", err)
	}

	return nil
}

// DeleteSession removes a session
func (r *SessionRepository) DeleteSession(ctx context.Context, channelID string) error {
	_, err := r.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			"channel_id": &types.AttributeValueMemberS{Value: channelID},
		},
	})
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}

	return nil
}
