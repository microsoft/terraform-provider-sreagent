terraform {
  required_providers {
    sreagent = {
      source  = "microsoft/sreagent"
      version = "~> 0.1"
    }
  }
}

provider "sreagent" {
  endpoint = "https://my-sre-agent.eastus2.azuresre.ai"
  use_cli  = true
}
