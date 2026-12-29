# Remote server that needs no credentials. The main agent can use all of its tools.
resource "sreagent_mcp_server" "microsoft_learn" {
  name                        = "microsoft-learn"
  endpoint                    = "https://learn.microsoft.com/api/mcp"
  tools_visible_to_meta_agent = ["*"]
}

# Recommended for servers that accept Microsoft Entra tokens: managed identity, so there is no secret to rotate.
resource "sreagent_mcp_server" "contoso_inventory" {
  name                   = "contoso-inventory"
  endpoint               = "https://inventory.contoso.com/mcp"
  auth_type              = "AzureARM"
  identity               = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/inventory-reader"
  token_scope            = "api://contoso-inventory/.default"
  require_approval_tools = ["delete_item"]
}

# API key in a header. The key is never stored in Terraform plan or state; increase credentials_wo_version to rotate it.
variable "status_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "sreagent_mcp_server" "contoso_status" {
  name                   = "contoso-status"
  endpoint               = "https://status.contoso.com/mcp"
  auth_type              = "CustomHeaders"
  headers_wo             = { "X-Api-Key" = var.status_api_key }
  credentials_wo_version = 1
}

# Local server process that the agent starts.
resource "sreagent_mcp_server" "memory" {
  name      = "memory"
  transport = "stdio"
  command   = "npx"
  args      = ["-y", "@modelcontextprotocol/server-memory"]
}
