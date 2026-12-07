terraform {
  required_providers {
    ocibundle = { source = "segator/ocibundle" }
  }
}

provider "ocibundle" {
  registry = "registry.example.com"
  # Credentials from OCIBUNDLE_USERNAME / OCIBUNDLE_PASSWORD.
}
