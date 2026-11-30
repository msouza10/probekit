resource "azurerm_user_assigned_identity" "collector" {
  name                = "id-probekit-collector"
  location            = azurerm_resource_group.main.location
  resource_group_name = azurerm_resource_group.main.name
}

# A API Go lê o Cosmos como um principal de serviço do Entra com certificado (ADR-0014):
# papel Cosmos DB Built-in Data Reader (...0001), só leitura, com escopo só no contêiner.
# Sem `api_reader_principal_id`, nada é criado.
resource "azurerm_cosmosdb_sql_role_assignment" "api_reader" {
  count               = var.api_reader_principal_id == "" ? 0 : 1
  resource_group_name = azurerm_resource_group.main.name
  account_name        = azurerm_cosmosdb_account.main.name
  role_definition_id  = "${azurerm_cosmosdb_account.main.id}/sqlRoleDefinitions/00000000-0000-0000-0000-000000000001"
  principal_id        = var.api_reader_principal_id
  scope               = "${azurerm_cosmosdb_account.main.id}/dbs/${azurerm_cosmosdb_sql_database.main.name}/colls/${azurerm_cosmosdb_sql_container.vouchers.name}"
}

resource "azurerm_cosmosdb_sql_role_assignment" "collector" {
  resource_group_name = azurerm_resource_group.main.name
  account_name        = azurerm_cosmosdb_account.main.name
  role_definition_id  = "${azurerm_cosmosdb_account.main.id}/sqlRoleDefinitions/00000000-0000-0000-0000-000000000002"
  principal_id        = azurerm_user_assigned_identity.collector.principal_id
  scope               = "${azurerm_cosmosdb_account.main.id}/dbs/${azurerm_cosmosdb_sql_database.main.name}/colls/${azurerm_cosmosdb_sql_container.vouchers.name}"
}
