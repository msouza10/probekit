resource "azurerm_resource_group" "main" {
  name     = "rg-probekit-vouchers"
  location = var.location
}
