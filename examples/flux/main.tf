terraform {
  required_providers {
    ocibundle  = { source = "segator/ocibundle" }
    kubernetes = { source = "hashicorp/kubernetes" }
  }
}

variable "registry" { type = string }
variable "repository" { type = string }
variable "files" { type = map(string) }
variable "kubeconfig_path" { type = string }

provider "ocibundle" {
  registry = var.registry
}

provider "kubernetes" {
  config_path = var.kubeconfig_path
}

resource "ocibundle_artifact" "gitops" {
  repository = var.repository
  files      = var.files
}

# Flux controllers/CRDs and the registry-pull secret must already exist.
resource "kubernetes_manifest" "source" {
  manifest = {
    apiVersion = "source.toolkit.fluxcd.io/v1"
    kind       = "OCIRepository"
    metadata   = { name = "example-gitops", namespace = "flux-system" }
    spec = {
      interval  = "1m"
      url       = ocibundle_artifact.gitops.repository_url
      ref       = { digest = ocibundle_artifact.gitops.digest }
      secretRef = { name = "registry-pull" }
    }
  }
}

resource "kubernetes_manifest" "root" {
  manifest = {
    apiVersion = "kustomize.toolkit.fluxcd.io/v1"
    kind       = "Kustomization"
    metadata   = { name = "example-gitops", namespace = "flux-system" }
    spec = {
      interval  = "1m"
      path      = "./"
      prune     = true
      sourceRef = { kind = "OCIRepository", name = "example-gitops" }
    }
  }
  depends_on = [kubernetes_manifest.source]
}

# This example delivers the source and root only. A deployment gate must check
# the expected revision and current generation, plus the product's health checks.
# Neither this publication provider nor depends_on implies cluster readiness.
