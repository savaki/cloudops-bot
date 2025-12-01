import { query } from "@anthropic-ai/claude-agent-sdk";
import { SlackClient } from "./slack-client";
import { MQTTClient, MQTTMessage } from "./mqtt-client";
import { TimeoutManager } from "./timeout-manager";
import { isAwsCommandAllowed, getAllowedOperationsDescription } from "./tools/aws-cli";

export interface AgentConfig {
  slackBotToken: string;
  channelId: string;
  conversationId: string;
  environment: string;
  region?: string;
  initialCommand?: string;
  warnAfterMinutes?: number;
  shutdownAfterWarningMinutes?: number;
}

const SYSTEM_PROMPT = `You are CloudOps Bot, an AWS cloud operations assistant running in a Fargate container.

You have READ-ONLY access to AWS services via the AWS CLI (the Bash tool). You can help users:
- Investigate infrastructure issues
- Check resource status and configurations
- Analyze logs and metrics
- Review security groups, IAM policies, and network configurations
- Examine CloudFormation stacks and their resources

${getAllowedOperationsDescription()}

IMPORTANT GUIDELINES:
1. Always explain what you're checking before running commands
2. Summarize findings in a clear, actionable format
3. If you encounter permission errors, explain what access would be needed
4. Never attempt to make changes - you have read-only access
5. Be concise in Slack - use bullet points and code blocks for output
6. Only use AWS CLI commands via Bash - all other tools are restricted

When the user says "done", "exit", "quit", or "bye", acknowledge and end the conversation.
`;

const SHUTDOWN_COMMANDS = ["done", "exit", "quit", "shutdown", "bye"];

export class AgentLoop {
  private slackClient: SlackClient;
  private mqttClient: MQTTClient;
  private timeoutManager: TimeoutManager | null = null;
  private running = false;
  private config: AgentConfig;
  private processingMessage = false;

  constructor(config: AgentConfig) {
    this.config = config;
    this.slackClient = new SlackClient(
      config.slackBotToken,
      config.channelId
    );
    this.mqttClient = new MQTTClient(
      config.channelId,
      config.environment,
      config.region
    );
  }

  async start(): Promise<void> {
    console.log(`Starting agent for conversation: ${this.config.conversationId}`);
    console.log(`Channel: ${this.config.channelId}`);
    console.log(`Environment: ${this.config.environment}`);

    this.running = true;

    // Set up timeout manager
    this.timeoutManager = new TimeoutManager(
      {
        onWarning: () => this.sendWarning(),
        onShutdown: () => this.shutdown("timeout"),
      },
      this.config.warnAfterMinutes ?? 25,
      this.config.shutdownAfterWarningMinutes ?? 5
    );

    // Connect to MQTT and subscribe to inbox
    await this.mqttClient.connect();
    await this.mqttClient.subscribe((message: MQTTMessage) => {
      this.handleUserMessage(message.text, message.userId);
    });

    // Post initial greeting
    await this.slackClient.postMessage(
      "CloudOps Bot is ready! I can help you investigate AWS infrastructure. " +
        "Ask me anything about your EC2 instances, ECS services, Lambda functions, " +
        "CloudWatch logs, and more.\n\n" +
        "_Type `done` when you're finished._"
    );

    // Process initial command if provided
    if (this.config.initialCommand) {
      await this.processMessage(this.config.initialCommand);
    }
  }

  private async handleUserMessage(text: string, userId: string): Promise<void> {
    if (!this.running) return;

    // Ignore empty messages
    if (!text || !text.trim()) return;

    console.log(`Received message from user ${userId}: ${text.substring(0, 50)}...`);

    // Reset inactivity timer
    this.timeoutManager?.resetTimer();

    // Check for shutdown command
    if (this.isShutdownCommand(text)) {
      await this.shutdown("user_request");
      return;
    }

    // Process the message
    await this.processMessage(text);
  }

  private async processMessage(text: string): Promise<void> {
    // Prevent concurrent message processing
    if (this.processingMessage) {
      console.log("Already processing a message, queuing...");
      return;
    }

    this.processingMessage = true;

    try {
      console.log(`Processing message: ${text.substring(0, 100)}...`);

      // Post "thinking" indicator
      await this.slackClient.postMessage("_Analyzing..._");

      // Use the Claude Agent SDK to process the message
      let fullResponse = "";

      const result = query({
        prompt: text,
        options: {
          systemPrompt: SYSTEM_PROMPT,
          allowedTools: ["Bash"],
          maxTurns: 20,
          permissionMode: "bypassPermissions",
          // Custom permission handler to restrict Bash to AWS commands only
          canUseTool: async (toolName: string, input: Record<string, unknown>) => {
            if (toolName === "Bash") {
              const command = (input.command as string) || "";

              // Only allow AWS CLI commands
              if (!command.trim().startsWith("aws ")) {
                return {
                  behavior: "deny" as const,
                  message: "Only AWS CLI commands are allowed. Start your command with 'aws '.",
                };
              }

              // Check if the AWS command is allowed (read-only metadata)
              const awsCommand = command.replace(/^aws\s+/, "").trim();
              const check = isAwsCommandAllowed(awsCommand);

              if (!check.allowed) {
                return {
                  behavior: "deny" as const,
                  message: check.reason || "This AWS command is not allowed.",
                };
              }

              return {
                behavior: "allow" as const,
                updatedInput: input,
              };
            }

            // Deny all other tools
            return {
              behavior: "deny" as const,
              message: "Only the Bash tool with AWS CLI commands is allowed.",
            };
          },
        },
      });

      // Stream through results and collect the response
      for await (const message of result) {
        if (message.type === "assistant") {
          // Extract text content from the message
          const content = message.message?.content;
          if (Array.isArray(content)) {
            for (const block of content) {
              if (block.type === "text") {
                fullResponse += block.text;
              }
            }
          }
        } else if (message.type === "result") {
          if (message.subtype === "success") {
            console.log(`Query completed. Duration: ${message.duration_ms}ms`);
            // The final result text is in message.result
            if (message.result && typeof message.result === "string") {
              fullResponse = message.result;
            }
          } else {
            // Handle error subtypes: error_during_execution, error_max_turns, etc.
            console.error("Query error:", message.subtype, message.errors);
            const errorMessages = message.errors?.join(", ") || message.subtype;
            fullResponse = `Error: ${errorMessages}`;
          }
        }
      }

      // Post response to Slack
      if (fullResponse) {
        // Split long responses into chunks if needed (Slack has 4000 char limit)
        const chunks = this.splitMessage(fullResponse, 3900);
        for (const chunk of chunks) {
          await this.slackClient.postMessage(chunk);
        }
      }
    } catch (error) {
      console.error("Error processing message:", error);
      await this.slackClient.postMessage(
        `Error: ${error instanceof Error ? error.message : "Unknown error occurred"}`
      );
    } finally {
      this.processingMessage = false;
    }
  }

  private splitMessage(text: string, maxLength: number): string[] {
    if (text.length <= maxLength) return [text];

    const chunks: string[] = [];
    let remaining = text;

    while (remaining.length > 0) {
      if (remaining.length <= maxLength) {
        chunks.push(remaining);
        break;
      }

      // Find a good break point (newline or space)
      let breakPoint = remaining.lastIndexOf("\n", maxLength);
      if (breakPoint === -1 || breakPoint < maxLength / 2) {
        breakPoint = remaining.lastIndexOf(" ", maxLength);
      }
      if (breakPoint === -1 || breakPoint < maxLength / 2) {
        breakPoint = maxLength;
      }

      chunks.push(remaining.substring(0, breakPoint));
      remaining = remaining.substring(breakPoint).trim();
    }

    return chunks;
  }

  private isShutdownCommand(text: string): boolean {
    const lower = text.toLowerCase().trim();
    return SHUTDOWN_COMMANDS.includes(lower);
  }

  private async sendWarning(): Promise<void> {
    console.log("Sending inactivity warning");
    await this.slackClient.postMessage(
      "This conversation will shut down in 5 minutes due to inactivity. " +
        "Send a message to continue, or type `done` to end now."
    );
  }

  private async shutdown(reason: "timeout" | "user_request"): Promise<void> {
    console.log(`Shutting down: ${reason}`);
    this.running = false;
    this.timeoutManager?.stop();

    const message =
      reason === "timeout"
        ? "Conversation ended due to inactivity. No further messages will be processed. " +
          "Mention @cloudops in any channel to start a new conversation."
        : "Conversation ended. Thanks for using CloudOps Bot! " +
          "Mention @cloudops in any channel to start a new conversation.";

    await this.slackClient.postMessage(message);
    await this.mqttClient.disconnect();

    // Give time for message to be sent
    setTimeout(() => process.exit(0), 1000);
  }
}
