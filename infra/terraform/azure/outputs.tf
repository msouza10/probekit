# Não são segredos. O principal_id vai no "Allowed Service Principal ID"
# da identidade de máquina do Infisical.
output "collector_principal_id" {
  value = azurerm_user_assigned_identity.collector.principal_id
}

output "collector_client_id" {
  value = azurerm_user_assigned_identity.collector.client_id
}
