terraform {
  required_version = ">= 1.6"

  required_providers {
    azurerm = {
      source  = "hashicorp/azurerm"
      version = "5.15.0"
    }
  }
}

# Autenticacao por OIDC (credencial federada do GitHub Actions): nenhum segredo.
# Os IDs vem das variaveis de ambiente ARM_CLIENT_ID, ARM_TENANT_ID e ARM_SUBSCRIPTION_ID.
provider "azurerm" {
  features {}
  use_oidc = true
}
