package iot

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/iot"
	"github.com/aws/aws-sdk-go-v2/service/iotdataplane"
)

// Message represents a message to be published to IoT Core
type Message struct {
	MessageID string `json:"messageId"`
	ChannelID string `json:"channelId"`
	UserID    string `json:"userId"`
	Text      string `json:"text"`
	ThreadTS  string `json:"threadTs,omitempty"`
	Timestamp int64  `json:"timestamp"`
}

// Client is a wrapper around AWS IoT Data Plane SDK for MQTT publishing
type Client struct {
	dataClient *iotdataplane.Client
	endpoint   string
}

// NewClient creates a new IoT client
func NewClient(ctx context.Context, cfg aws.Config) (*Client, error) {
	// Get IoT endpoint
	iotClient := iot.NewFromConfig(cfg)
	endpointResp, err := iotClient.DescribeEndpoint(ctx, &iot.DescribeEndpointInput{
		EndpointType: aws.String("iot:Data-ATS"),
	})
	if err != nil {
		return nil, fmt.Errorf("describe endpoint: %w", err)
	}

	endpoint := *endpointResp.EndpointAddress

	// Create data plane client with the IoT endpoint
	dataClient := iotdataplane.NewFromConfig(cfg, func(o *iotdataplane.Options) {
		o.BaseEndpoint = aws.String(fmt.Sprintf("https://%s", endpoint))
	})

	return &Client{
		dataClient: dataClient,
		endpoint:   endpoint,
	}, nil
}

// PublishMessage publishes a retained message to an IoT topic for a specific channel.
// Use this for initial messages where the subscriber may not be connected yet.
func (c *Client) PublishMessage(ctx context.Context, environment, channelID string, msg *Message) error {
	return c.publish(ctx, environment, channelID, msg, true)
}

// PublishMessageNoRetain publishes a non-retained message to an IoT topic.
// Use this for follow-up messages where the subscriber is already connected.
func (c *Client) PublishMessageNoRetain(ctx context.Context, environment, channelID string, msg *Message) error {
	return c.publish(ctx, environment, channelID, msg, false)
}

func (c *Client) publish(ctx context.Context, environment, channelID string, msg *Message, retain bool) error {
	// Set timestamp if not already set
	if msg.Timestamp == 0 {
		msg.Timestamp = time.Now().Unix()
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	topic := FormatTopic(environment, channelID)

	_, err = c.dataClient.Publish(ctx, &iotdataplane.PublishInput{
		Topic:   aws.String(topic),
		Qos:     1, // QoS 1 = at least once delivery
		Retain:  retain,
		Payload: payload,
	})
	if err != nil {
		return fmt.Errorf("publish to topic %s: %w", topic, err)
	}

	return nil
}

// Endpoint returns the IoT endpoint address
func (c *Client) Endpoint() string {
	return c.endpoint
}

// FormatTopic returns the MQTT topic for a given environment and channel.
// Format: cloudops/{environment}/{channelID}/inbox
func FormatTopic(environment, channelID string) string {
	return fmt.Sprintf("cloudops/%s/%s/inbox", environment, channelID)
}
