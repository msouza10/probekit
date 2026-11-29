resource "azurerm_container_app_job" "collector" {
  name                         = "job-probekit-collector"
  location                     = azurerm_resource_group.main.location
  resource_group_name          = azurerm_resource_group.main.name
  container_app_environment_id = azurerm_container_app_environment.main.id

  replica_timeout_in_seconds = 900
  replica_retry_limit        = 1

  schedule_trigger_config {
    cron_expression = var.collector_cron # UTC
  }

  identity {
    type         = "UserAssigned"
    identity_ids = [azurerm_user_assigned_identity.collector.id]
  }

  template {
    container {
      name   = "collector"
      image  = var.collector_image
      cpu    = 0.25
      memory = "0.5Gi"

      env {
        name  = "COSMOS_ENDPOINT"
        value = azurerm_cosmosdb_account.main.endpoint
      }
      env {
        name  = "COSMOS_DATABASE"
        value = azurerm_cosmosdb_sql_database.main.name
      }
      env {
        name  = "COSMOS_CONTAINER"
        value = azurerm_cosmosdb_sql_container.vouchers.name
      }
      env {
        name  = "INFISICAL_IDENTITY_ID"
        value = var.infisical_identity_id
      }
      env {
        name  = "INFISICAL_PROJECT_ID"
        value = var.infisical_project_id
      }
      env {
        name  = "INFISICAL_ENVIRONMENT"
        value = var.infisical_environment
      }
      # Com identidade de usuário, o SDK precisa saber qual usar.
      env {
        name  = "AZURE_CLIENT_ID"
        value = azurerm_user_assigned_identity.collector.client_id
      }
    }
  }

  # Sem blocos secret (as chaves dos LLMs vêm do Infisical) e sem registry
  # (o pacote no GHCR é público).
}
