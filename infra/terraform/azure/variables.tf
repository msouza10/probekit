variable "location" {
  type    = string
  default = "brazilsouth"
}

# Nome da conta Cosmos: único no mundo, 3 a 44 caracteres, minúsculas e números.
variable "cosmos_account_name" {
  type = string
}

variable "cosmos_database_name" {
  type    = string
  default = "vouchers"
}

variable "cosmos_container_name" {
  type    = string
  default = "vouchers"
}

# E-mail do alerta de orçamento. Dado pessoal: fica só no tfvars local ou na
# variável do ambiente, nunca no repositório.
variable "budget_alert_email" {
  type = string
}

variable "budget_amount" {
  type    = number
  default = 5
}

# Imagem do coletor, sempre pelo SHA do commit de 40 caracteres (nunca latest).
# Ex.: ghcr.io/msouza10/probekit-voucher-collector:<sha>
variable "collector_image" {
  type = string

  validation {
    condition     = can(regex(":[0-9a-f]{40}$", var.collector_image))
    error_message = "collector_image deve terminar em :<SHA do commit com 40 caracteres>; latest e tags soltas nao sao aceitas."
  }
}

variable "collector_cron" {
  type    = string
  default = "0 * * * *"
}

# Configuração (não secreta) do Infisical, de onde o job lê as chaves dos LLMs.
variable "infisical_identity_id" {
  type = string
}

variable "infisical_project_id" {
  type = string
}

variable "infisical_environment" {
  type    = string
  default = "prod"
}
