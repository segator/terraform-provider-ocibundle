terraform {
  required_providers {
    ocibundle = { source = "segator/ocibundle" }
  }
}

provider "ocibundle" {
  registry = var.registry
}

variable "registry" {
  type = string
}

variable "radid_enabled" {
  type    = bool
  default = true
}

locals {
  apps = merge(
    { core = "1.0.0" },
    var.radid_enabled ? { radid = "2.0.0" } : {}
  )

  files = merge(
    {
      "kustomization.yaml" = yamlencode({
        apiVersion = "kustomize.config.k8s.io/v1beta1"
        kind       = "Kustomization"
        resources  = [for name in sort(keys(local.apps)) : "apps/${name}.yaml"]
      })
    },
    {
      for name, version in local.apps : "apps/${name}.yaml" => templatefile("${path.module}/helmrelease.yaml.tftpl", {
        name    = name
        version = version
      })
    }
  )
}

resource "ocibundle_artifact" "example" {
  repository = "team/gitops/cluster-a/product"
  files      = local.files
}

output "artifact" {
  value = {
    url    = ocibundle_artifact.example.repository_url
    tag    = ocibundle_artifact.example.tag
    digest = ocibundle_artifact.example.digest
  }
}
