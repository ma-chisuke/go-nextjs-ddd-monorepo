output "endpoint" {
  description = "The address of the writer of the cluster."
  value       = aws_rds_cluster.this.endpoint
}

output "port" {
  description = "The port of PostgreSQL."
  value       = local.port
}

output "database_name" {
  description = "The name of the database that every context shares."
  value       = aws_rds_cluster.this.database_name
}

output "security_group_id" {
  description = "The ID of the security group of the cluster. A context lets its tasks connect with an ingress rule in this group, from the security group of its tasks, on the port of PostgreSQL."
  value       = aws_security_group.cluster.id
}

output "runtime_secret_arns" {
  description = "The ARN of the secret of the runtime role of each context, by context. The key `url` of the secret is the `DATABASE_URL` of the service of that context: its task definition reads it with `valueFrom = \"<ARN>:url::\"`, and its execution role needs `secretsmanager:GetSecretValue` on the ARN. The key `read_url`, the same URL on the reader endpoint, is its `DATABASE_READ_URL` while `has_reader` is true."
  value       = { for context in var.contexts : context => aws_secretsmanager_secret.role["${context}/runtime"].arn }
}

output "has_reader" {
  description = "Whether the cluster has a reader, which it has with more than one instance. Then the service of each context reads the key `read_url` of the secret of its runtime role, the URL of the reader endpoint, as `DATABASE_READ_URL` (TPL-0032), with `valueFrom = \"<ARN>:read_url::\"`. The secret holds the key in any case; without a reader, the reader endpoint reaches the writer, and the service reads from the writer through `DATABASE_URL` alone. Pass it on as `database.has_reader` of the module context-service."
  value       = local.has_reader
}

output "db_task" {
  description = "What `aws ecs run-task` needs to run the task that prepares the database, once at each deploy, before the services start: the task definition, the private subnets and the security group of its network configuration (awsvpc, without a public address), and the name of its container."
  value = {
    task_definition_arn = aws_ecs_task_definition.db.arn
    subnet_ids          = var.task_subnet_ids
    security_group_id   = aws_security_group.task.id
    container_name      = local.container_name
  }
}

output "instance_identifiers" {
  description = "The identifiers of the instances of the cluster, `<environment>-1` for the writer and on: the dimension `DBInstanceIdentifier` of their metrics in CloudWatch, for the alarms (infra/modules/monitoring)."
  value       = aws_rds_cluster_instance.this[*].identifier
}

output "serverless" {
  description = "Whether the instances are Aurora Serverless v2, whose metric `ACUUtilization` says how close an instance is to the maximum capacity of the cluster."
  value       = local.serverless
}
