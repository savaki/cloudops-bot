import { WebClient } from "@slack/web-api";

/**
 * Simplified Slack client using Web API only.
 * Message reception is handled via MQTT, this client is just for posting.
 */
export class SlackClient {
  private webClient: WebClient;
  private channelId: string;

  constructor(botToken: string, channelId: string) {
    this.webClient = new WebClient(botToken);
    this.channelId = channelId;
  }

  async postMessage(text: string): Promise<void> {
    try {
      await this.webClient.chat.postMessage({
        channel: this.channelId,
        text,
        mrkdwn: true,
      });
    } catch (error) {
      console.error("Failed to post message to Slack:", error);
      throw error;
    }
  }

  getChannelId(): string {
    return this.channelId;
  }
}
