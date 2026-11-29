terraform {
  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "5.15.0"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "5.26.0"
    }
    oci = {
      source  = "oracle/oci"
      version = "5.26.0"
    }
  }
}

# Autenticacao por OIDC (credencial federada do GitHub Actions): nenhum segredo.
# Os IDs vem das variaveis de ambiente ARM_CLIENT_ID, ARM_TENANT_ID e ARM_SUBSCRIPTION_ID.
provider "azurerm" {
  features {}
  use_oidc = true
}

provider "cloudflare" {
  api_token = var.cf_api_token
}

provider "oci" {
  region           = "sa-saopaulo-1"
  tenancy_ocid     = var.tenancy_ocid
  user_ocid        = var.user_ocid
  fingerprint      = var.fingerprint
  private_key_path = var.private_key_path
}

# linux variables

# chave publica SSH injetada nas maquinas (par: infra/ssh/probekit.key)
variable "ssh_public_key" {
  type = string
}

# cloudflare variables

variable "cf_api_token" {
  type = string
}

variable "fqdn_name" {
  type    = string
  default = "probekit.cc"
}

variable "zone_id" {
  type = string
}

# oci variables

variable "instance_availability_domain" {
  type = string
}

variable "tenancy_ocid" {
  type = string
}

variable "compartment_id" {
  type = string
}

variable "user_ocid" {
  type = string
}

variable "fingerprint" {
  type = string
}

# caminho do .pem da API da OCI (nao e a chave SSH das maquinas)
variable "private_key_path" {
  type = string
}

# azure variables

# unico na Azure inteira: 3 a 44 caracteres, minusculas e numeros
variable "cosmos_account_name" {
  type = string
}

# email do alerta de orcamento: dado pessoal, so no tfvars local (nunca no repositorio)
variable "budget_alert_email" {
  type = string
}

# imagem do coletor, sempre por SHA (ex.: ghcr.io/<dono>/probekit-voucher-collector:<sha>)
variable "collector_image" {
  type = string
}

variable "infisical_identity_id" {
  type = string
}

variable "infisical_project_id" {
  type = string
}

module "azure" {
  source = "./azure"

  cosmos_account_name   = var.cosmos_account_name
  budget_alert_email    = var.budget_alert_email
  collector_image       = var.collector_image
  infisical_identity_id = var.infisical_identity_id
  infisical_project_id  = var.infisical_project_id
}

module "oci" {
  source = "./oci"

  instance_availability_domain = var.instance_availability_domain
  tenancy_ocid                 = var.tenancy_ocid
  compartment_id               = var.compartment_id

  # variables for other module

  ssh_public_key = var.ssh_public_key
}

module "cloudflare" {
  source = "./cloudflare"

  cf_api_token = var.cf_api_token
  fqdn_name    = var.fqdn_name
  zone_id      = var.zone_id

  # variables for other module

  nlb_ip_address = module.oci.nlb_ip_address
}

output "api_probekit_public_ip" {
  value = module.oci.api_probekit_public_ip
}

# nao sao segredos; o principal_id vai no "Allowed Service Principal ID" do Infisical
output "collector_principal_id" {
  value = module.azure.collector_principal_id
}

output "collector_client_id" {
  value = module.azure.collector_client_id
}