terraform {
  required_version = ">= 1.5"
}

variable "region" { default = "ap-south-1" }

provider "aws" { region = var.region }

resource "aws_db_instance" "primary" {
  engine            = "postgres"
  engine_version    = "15"
  instance_class    = "db.r6g.xlarge"
  allocated_storage = 200
  multi_az          = true
  username          = "payments"
  password          = var.db_password
  skip_final_snapshot = false
}

resource "aws_msk_cluster" "events" {
  cluster_name           = "payments-events"
  kafka_version          = "3.6.0"
  number_of_broker_nodes = 3
  broker_node_group_info {
    instance_type = "kafka.m5.large"
    client_subnets = var.subnets
    security_groups = [var.sg]
  }
}

resource "aws_elasticache_replication_group" "redis" {
  replication_group_id       = "payments"
  description                = "payments redis"
  node_type                  = "cache.r7g.large"
  num_cache_clusters         = 2
  automatic_failover_enabled = true
  engine                     = "redis"
  engine_version             = "7.1"
}

resource "aws_eks_cluster" "this" {
  name     = "payments"
  role_arn = var.eks_role_arn
  vpc_config { subnet_ids = var.subnets }
}

variable "db_password" { sensitive = true }
variable "subnets"     { type = list(string) }
variable "sg"          { type = string }
variable "eks_role_arn" { type = string }