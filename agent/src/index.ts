import { AgentLoop, AgentConfig } from "./agent-loop";

/**
 * Load configuration from environment variables.
 */
function loadConfig(): AgentConfig {
  const slackBotToken = process.env.SLACK_BOT_TOKEN;
  const channelId = process.env.CHANNEL_ID;
  const conversationId = process.env.CONVERSATION_ID;
  const environment = process.env.ENVIRONMENT;

  // Validate required environment variables
  const missing: string[] = [];
  if (!slackBotToken) missing.push("SLACK_BOT_TOKEN");
  if (!channelId) missing.push("CHANNEL_ID");
  if (!conversationId) missing.push("CONVERSATION_ID");
  if (!environment) missing.push("ENVIRONMENT");

  if (missing.length > 0) {
    throw new Error(
      `Missing required environment variables: ${missing.join(", ")}`
    );
  }

  // Validate Bedrock configuration
  const useBedrock = process.env.CLAUDE_CODE_USE_BEDROCK === "1";
  if (!useBedrock) {
    console.warn(
      "WARNING: CLAUDE_CODE_USE_BEDROCK is not set to '1'. " +
        "Set this environment variable to use AWS Bedrock for Claude."
    );
  }

  // Optional: Check AWS region
  const awsRegion = process.env.AWS_REGION;
  if (!awsRegion) {
    console.warn(
      "WARNING: AWS_REGION is not set. AWS SDK will use default region."
    );
  }

  return {
    slackBotToken: slackBotToken!,
    channelId: channelId!,
    conversationId: conversationId!,
    environment: environment!,
    region: awsRegion,
    initialCommand: process.env.INITIAL_COMMAND,
    warnAfterMinutes: parseInt(
      process.env.WARN_AFTER_MINUTES || "25",
      10
    ),
    shutdownAfterWarningMinutes: parseInt(
      process.env.SHUTDOWN_AFTER_WARNING_MINUTES || "5",
      10
    ),
  };
}

/**
 * Main entry point.
 */
async function main(): Promise<void> {
  console.log("CloudOps Agent starting...");
  console.log(`Node version: ${process.version}`);
  console.log(`AWS Region: ${process.env.AWS_REGION || "(default)"}`);
  console.log(`Using Bedrock: ${process.env.CLAUDE_CODE_USE_BEDROCK === "1"}`);

  try {
    const config = loadConfig();
    console.log(`Conversation ID: ${config.conversationId}`);
    console.log(`Channel ID: ${config.channelId}`);
    console.log(`Environment: ${config.environment}`);
    console.log(
      `Timeouts: warn after ${config.warnAfterMinutes}min, ` +
        `shutdown ${config.shutdownAfterWarningMinutes}min after warning`
    );

    const agent = new AgentLoop(config);
    await agent.start();

    // Keep the process running
    console.log("Agent is running. Waiting for MQTT messages...");
  } catch (error) {
    console.error("Fatal error:", error);
    process.exit(1);
  }
}

// Handle uncaught errors
process.on("uncaughtException", (error) => {
  console.error("Uncaught exception:", error);
  process.exit(1);
});

process.on("unhandledRejection", (reason) => {
  console.error("Unhandled rejection:", reason);
  process.exit(1);
});

// Handle shutdown signals
process.on("SIGTERM", () => {
  console.log("Received SIGTERM, shutting down...");
  process.exit(0);
});

process.on("SIGINT", () => {
  console.log("Received SIGINT, shutting down...");
  process.exit(0);
});

// Run
main();
