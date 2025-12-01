import { mqtt, iot, auth } from "aws-iot-device-sdk-v2";
import { IoTClient, DescribeEndpointCommand } from "@aws-sdk/client-iot";

export interface MQTTMessage {
  messageId: string;
  channelId: string;
  userId: string;
  text: string;
  threadTs?: string;
  timestamp: number;
}

export type MessageHandler = (message: MQTTMessage) => void;

/**
 * MQTT client for connecting to AWS IoT Core
 */
export class MQTTClient {
  private connection: mqtt.MqttClientConnection | null = null;
  private channelId: string;
  private environment: string;
  private region: string;
  private clientId: string;
  private messageHandler: MessageHandler | null = null;

  constructor(channelId: string, environment: string, region: string = "us-west-2") {
    this.channelId = channelId;
    this.environment = environment;
    this.region = region;
    this.clientId = `cloudops-${channelId}-${Date.now()}`;
  }

  /**
   * Connect to AWS IoT Core using WebSocket with IAM credentials
   */
  async connect(): Promise<void> {
    console.log(`Connecting to IoT Core as ${this.clientId}...`);

    // Get IoT endpoint
    const iotClient = new IoTClient({ region: this.region });
    const endpointResponse = await iotClient.send(
      new DescribeEndpointCommand({ endpointType: "iot:Data-ATS" })
    );
    const endpoint = endpointResponse.endpointAddress;

    if (!endpoint) {
      throw new Error("Failed to get IoT endpoint");
    }

    console.log(`IoT endpoint: ${endpoint}`);

    // Build connection config using WebSocket with SigV4 (IAM auth)
    const configBuilder = iot.AwsIotMqttConnectionConfigBuilder.new_with_websockets({
      region: this.region,
      credentials_provider: auth.AwsCredentialsProvider.newDefault(),
    });

    configBuilder.with_endpoint(endpoint);
    configBuilder.with_client_id(this.clientId);
    configBuilder.with_clean_session(false); // Persistent session for message buffering

    const config = configBuilder.build();
    const client = new mqtt.MqttClient();
    this.connection = client.new_connection(config);

    // Set up event handlers
    this.connection.on("connect", () => {
      console.log("MQTT connected");
    });

    this.connection.on("disconnect", () => {
      console.log("MQTT disconnected");
    });

    this.connection.on("error", (error) => {
      console.error("MQTT error:", error);
    });

    this.connection.on("interrupt", (error) => {
      console.log("MQTT connection interrupted:", error);
    });

    this.connection.on("resume", (returnCode, sessionPresent) => {
      console.log(`MQTT connection resumed. Return code: ${returnCode}, Session present: ${sessionPresent}`);
    });

    // Connect
    await this.connection.connect();
    console.log("MQTT connection established");
  }

  /**
   * Subscribe to the inbox topic for this channel
   */
  async subscribe(handler: MessageHandler): Promise<void> {
    if (!this.connection) {
      throw new Error("Not connected to MQTT");
    }

    this.messageHandler = handler;
    const topic = `cloudops/${this.environment}/${this.channelId}/inbox`;

    console.log(`Subscribing to topic: ${topic}`);

    await this.connection.subscribe(
      topic,
      mqtt.QoS.AtLeastOnce,
      (topic: string, payload: ArrayBuffer) => {
        try {
          const message = JSON.parse(
            new TextDecoder().decode(payload)
          ) as MQTTMessage;
          console.log(`Received message on ${topic}:`, message.messageId);

          if (this.messageHandler) {
            this.messageHandler(message);
          }
        } catch (error) {
          console.error("Failed to parse MQTT message:", error);
        }
      }
    );

    console.log(`Subscribed to ${topic}`);
  }

  /**
   * Publish a message to a topic (for status updates, etc.)
   */
  async publish(subtopic: string, payload: object): Promise<void> {
    if (!this.connection) {
      throw new Error("Not connected to MQTT");
    }

    const topic = `cloudops/${this.environment}/${this.channelId}/${subtopic}`;
    const data = JSON.stringify(payload);

    await this.connection.publish(topic, data, mqtt.QoS.AtLeastOnce);
    console.log(`Published to ${topic}`);
  }

  /**
   * Disconnect from MQTT
   */
  async disconnect(): Promise<void> {
    if (this.connection) {
      console.log("Disconnecting from MQTT...");
      await this.connection.disconnect();
      this.connection = null;
      console.log("MQTT disconnected");
    }
  }

  /**
   * Get the channel ID
   */
  getChannelId(): string {
    return this.channelId;
  }
}
