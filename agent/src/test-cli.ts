#!/usr/bin/env ts-node

/**
 * CLI test script for testing the Claude Agent SDK integration
 * without needing Slack credentials.
 *
 * Usage:
 *   ANTHROPIC_API_KEY=sk-ant-... npx ts-node src/test-cli.ts "list my ec2 instances"
 */

import { query } from "@anthropic-ai/claude-agent-sdk";
import {
  isAwsCommandAllowed,
  getAllowedOperationsDescription,
} from "./tools/aws-cli";

const SYSTEM_PROMPT = `You are CloudOps Bot, an AWS cloud operations assistant.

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
5. Be concise - use bullet points and code blocks for output
6. Only use AWS CLI commands via Bash - all other tools are restricted
`;

async function main() {
  const userPrompt = process.argv.slice(2).join(" ") || "What AWS regions are available?";

  console.log("=".repeat(60));
  console.log("CloudOps Bot - CLI Test");
  console.log("=".repeat(60));
  console.log(`\nUser: ${userPrompt}\n`);
  console.log("-".repeat(60));

  try {
    const result = query({
      prompt: userPrompt,
      options: {
        systemPrompt: SYSTEM_PROMPT,
        allowedTools: ["Bash"],
        maxTurns: 10,
        permissionMode: "bypassPermissions",
        canUseTool: async (
          toolName: string,
          input: Record<string, unknown>
        ) => {
          if (toolName === "Bash") {
            const command = (input.command as string) || "";
            console.log(`\n[Tool: Bash] ${command}`);

            // Only allow AWS CLI commands
            if (!command.trim().startsWith("aws ")) {
              console.log("  -> DENIED: Not an AWS command");
              return {
                behavior: "deny" as const,
                message:
                  "Only AWS CLI commands are allowed. Start your command with 'aws '.",
              };
            }

            // Check if the AWS command is allowed
            const awsCommand = command.replace(/^aws\s+/, "").trim();
            const check = isAwsCommandAllowed(awsCommand);

            if (!check.allowed) {
              console.log(`  -> DENIED: ${check.reason}`);
              return {
                behavior: "deny" as const,
                message: check.reason || "This AWS command is not allowed.",
              };
            }

            console.log("  -> ALLOWED");
            return {
              behavior: "allow" as const,
              updatedInput: input,
            };
          }

          console.log(`\n[Tool: ${toolName}] DENIED - only Bash allowed`);
          return {
            behavior: "deny" as const,
            message: "Only the Bash tool with AWS CLI commands is allowed.",
          };
        },
      },
    });

    // Process results
    for await (const message of result) {
      if (message.type === "assistant") {
        const content = message.message?.content;
        if (Array.isArray(content)) {
          for (const block of content) {
            if (block.type === "text") {
              // Skip empty text blocks
              if (block.text.trim()) {
                console.log(`\nAssistant: ${block.text}`);
              }
            }
          }
        }
      } else if (message.type === "result") {
        console.log("\n" + "-".repeat(60));
        if (message.subtype === "success") {
          console.log(`\n✓ Completed (${message.duration_ms}ms)`);
          if (message.result) {
            console.log(`\nFinal response:\n${message.result}`);
          }
        } else {
          console.log(`\n✗ Error: ${message.subtype}`);
          if (message.errors) {
            console.log(`  ${message.errors.join(", ")}`);
          }
        }
      }
    }
  } catch (error) {
    console.error("\nError:", error);
    process.exit(1);
  }
}

main();
