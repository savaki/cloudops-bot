/**
 * AWS CLI command validation for CloudOps Bot.
 * Ensures only read-only metadata commands are allowed.
 */

/**
 * Patterns that read actual data content (blocked for security).
 * These operations could expose sensitive data.
 */
const BLOCKED_PATTERNS: RegExp[] = [
  // DynamoDB data reads
  /dynamodb\s+(get-item|query|scan|batch-get-item)/i,
  // S3 object reads
  /s3\s+(cp|get-object|sync|cat)/i,
  /s3api\s+get-object/i,
  // Secrets
  /secretsmanager\s+get-secret-value/i,
  /ssm\s+get-parameter.*--with-decryption/i,
  // Potentially dangerous operations
  /\b(rm|delete|terminate|stop|reboot)\b/i,
];

/**
 * Patterns for allowed read-only metadata commands.
 * These only retrieve metadata, not actual data content.
 */
const ALLOWED_PATTERNS: RegExp[] = [
  // ACM (Certificates)
  /^acm\s+(describe-|list-|get-certificate)/i,
  // API Gateway
  /^apigateway\s+get-/i,
  /^apigatewayv2\s+get-/i,
  // Auto Scaling
  /^autoscaling\s+(describe-)/i,
  // Bedrock
  /^bedrock\s+(get-|list-)/i,
  // CloudFormation
  /^cloudformation\s+(describe-|get-|list-)/i,
  // CloudWatch
  /^cloudwatch\s+(describe-|get-metric-|list-)/i,
  // CloudWatch Logs (metadata only)
  /^logs\s+(describe-|filter-log-events|get-log-events)/i,
  // CodePipeline
  /^codepipeline\s+(get-|list-)/i,
  // Cost Explorer
  /^ce\s+(get-cost-|describe-)/i,
  // DynamoDB (metadata only)
  /^dynamodb\s+(describe-|list-)/i,
  // EC2
  /^ec2\s+(describe-)/i,
  // ECR (Container Registry)
  /^ecr\s+(describe-|list-|get-repository-policy|get-lifecycle-policy)/i,
  // ECS
  /^ecs\s+(describe-|list-)/i,
  // EKS
  /^eks\s+(describe-|list-)/i,
  // ElastiCache
  /^elasticache\s+(describe-)/i,
  // ELB/ALB (Load Balancing)
  /^elbv2\s+(describe-)/i,
  /^elb\s+(describe-)/i,
  // EventBridge
  /^events\s+(describe-|list-)/i,
  // IAM
  /^iam\s+(get-|list-)/i,
  // Kinesis
  /^kinesis\s+(describe-|list-)/i,
  // Lambda
  /^lambda\s+(get-function|get-function-configuration|list-)/i,
  // RDS
  /^rds\s+(describe-|list-)/i,
  // Route53
  /^route53\s+(get-|list-)/i,
  // S3 (metadata only - list, head)
  /^s3\s+ls/i,
  /^s3api\s+(list-|head-|get-bucket-)/i,
  // SNS
  /^sns\s+(get-|list-)/i,
  // SQS
  /^sqs\s+(get-queue-|list-)/i,
  // SSM (metadata only)
  /^ssm\s+(describe-|list-|get-parameters-by-path)/i,
  // Step Functions
  /^stepfunctions\s+(describe-|list-|get-)/i,
  // STS (identity)
  /^sts\s+get-caller-identity/i,
];

export interface AwsCommandCheck {
  allowed: boolean;
  reason?: string;
}

/**
 * Check if an AWS CLI command is allowed (read-only metadata only).
 * The command should be the part after 'aws ', e.g., 'ec2 describe-instances'.
 */
export function isAwsCommandAllowed(command: string): AwsCommandCheck {
  const trimmedCommand = command.trim();

  // Check blocked patterns first
  for (const pattern of BLOCKED_PATTERNS) {
    if (pattern.test(trimmedCommand)) {
      return {
        allowed: false,
        reason:
          "Blocked: This command could read sensitive data content, which is not permitted. " +
          "Only metadata queries (describe-*, list-*) are allowed.",
      };
    }
  }

  // Verify it's an allowed read-only command
  let allowed = false;
  for (const pattern of ALLOWED_PATTERNS) {
    if (pattern.test(trimmedCommand)) {
      allowed = true;
      break;
    }
  }

  if (!allowed) {
    return {
      allowed: false,
      reason:
        "Only read-only metadata commands are allowed. " +
        "Supported patterns: describe-*, list-*, get-function, get-metric-*, etc. " +
        "Data reads (GetObject, GetItem, Query, Scan) are not permitted.",
    };
  }

  return { allowed: true };
}

/**
 * Get a human-readable description of allowed operations.
 */
export function getAllowedOperationsDescription(): string {
  return `
AWS CLI Tool - Read-Only Metadata Access

ALLOWED operations:
- ACM: describe-*, list-*, get-certificate (certificate metadata)
- API Gateway: get-* (REST and HTTP APIs)
- Auto Scaling: describe-* (groups, policies, activities)
- CloudFormation: describe-*, get-*, list-*
- CloudWatch: describe-*, get-metric-*, list-*
- CloudWatch Logs: describe-*, filter-log-events, get-log-events
- CodePipeline: get-*, list-* (pipeline status)
- Cost Explorer: get-cost-*, describe-*
- DynamoDB: describe-*, list-* (tables, backups - no data reads)
- EC2: describe-* (instances, security groups, VPCs, subnets, etc.)
- ECR: describe-*, list-*, get-repository-policy, get-lifecycle-policy
- ECS: describe-*, list-* (clusters, services, tasks)
- EKS: describe-*, list-* (Kubernetes clusters)
- ElastiCache: describe-*
- ELB/ALB: describe-* (load balancers, target groups, listeners)
- EventBridge: describe-*, list-* (rules, schedules)
- IAM: get-*, list-* (roles, policies, users)
- Kinesis: describe-*, list-* (streams)
- Lambda: get-function, get-function-configuration, list-*
- RDS: describe-*, list-* (instances, clusters, snapshots)
- Route53: get-*, list-* (hosted zones, DNS records)
- S3: ls, list-*, head-*, get-bucket-* (bucket metadata only)
- SNS: get-*, list-*
- SQS: get-queue-*, list-*
- SSM: describe-*, list-*, get-parameters-by-path (metadata only)
- Step Functions: describe-*, list-*, get-*
- STS: get-caller-identity
- Bedrock: get-*, list-*

BLOCKED operations:
- S3: get-object, cp, sync (reading file contents)
- DynamoDB: get-item, query, scan, batch-get-item (reading data)
- Secrets Manager: get-secret-value
- SSM: get-parameter --with-decryption
- Any mutating operations (delete, terminate, stop, etc.)
`.trim();
}
