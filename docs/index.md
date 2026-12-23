---
page_title: "Bowtie Provider"
description: |-
  The Bowtie provider for Terraform configures your Bowtie installation via native Terraform resources instead of the Controller web interface. Use the provider to declaratively manage API resources such as resource groups, DNS resources, user groups, and more.
  
  Note that you must configure appropriate credentials to authenticate with the Bowtie API before you can use this provider.
  
  For more documentation about installing and configuring Bowtie, refer to the official [Bowtie documentation](https://docs.bowtie.works/).
---

# Bowtie Provider

The Bowtie provider for Terraform configures your Bowtie installation via native Terraform resources instead of the Controller web interface. Use the provider to declaratively manage API resources such as resource groups, DNS resources, user groups, and more.

Note that you must configure appropriate credentials to authenticate with the Bowtie API before you can use this provider.

For more documentation about installing and configuring Bowtie, refer to the official [Bowtie documentation](https://docs.bowtie.works/).

The provider works with any Bowtie Controller it can reach over HTTPS, in any cloud or on premises.

## Where to start

- **You already have a deployment.** Follow [Manage an existing deployment](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/guides/manage-existing-deployment) to bring your sites, resources, policies, groups, and DNS settings under Terraform without recreating them.
- **You want to manage access.** See [`bowtie_policy`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/policy), [`bowtie_resource`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/resource), and [`bowtie_resource_group`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/resource_group).
- **You want to approve devices and Controllers.** See [`bowtie_device_approval`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/device_approval), [`bowtie_device_group_membership`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/device_group_membership), and [`bowtie_controller_approval`](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs/resources/controller_approval).
- **You are building new Controllers.** The [starter kits](https://github.com/bowtieworks/terraform-cloud-starter-kits) have example code for AWS, Azure, and Google Cloud.

## Authentication

The provider authenticates to the Controller as a Bowtie user. Create a **dedicated service account** for Terraform rather than reusing a human administrator's login:

- Add a local administrator in the Controller that is used only by automation, and grant it the least privilege it needs, for example, a Limited Administrator scoped to just the areas Terraform manages, such as policies and resources.
- In an organization that uses SSO, keep this as a separate local account. Your administrators sign in through your identity provider; the automation account is independent, so it can be rotated or disabled on its own without affecting anyone's access.
- Rotate the account's password on a regular schedule. Because it is dedicated to Terraform, you can rotate or revoke it without disrupting human logins.

!> Supply the service account's credentials from a secrets manager or your CI secret store, never from version-controlled Terraform configuration. Set the `BOWTIE_USERNAME` and `BOWTIE_PASSWORD` environment variables (and `BOWTIE_HOST` for the endpoint) and leave `username` and `password` unset in the `bowtie { }` block. Passing credentials as plain values in the provider block is supported but strongly discouraged.

You may also inject credentials with [Terraform `TF_VAR` environment variables](https://developer.hashicorp.com/terraform/cli/config/environment-variables#tf_var_name), for example, pulling them from HashiCorp Vault, and reference them as `var.*` in the provider block.

## Example Usage

```terraform
# Authenticate Terraform with a DEDICATED Bowtie service account: a local
# administrator created solely for automation and scoped to the least
# privilege it needs. Do not reuse a human administrator's credentials, and in
# an SSO-backed organization keep this as a separate local account so that
# automation never depends on a person's identity.
#
# Supply the account's credentials from a secrets manager or CI secret store
# through the BOWTIE_USERNAME and BOWTIE_PASSWORD environment variables (and
# BOWTIE_HOST for the endpoint). Leave them out of your Terraform configuration.

provider "bowtie" {
  host = "https://bowtie.example.com"
}

# Equivalent: inject the same credentials as Terraform variables (for example,
# sourced from HashiCorp Vault or a CI secret) via TF_VAR_bowtie_username and
# TF_VAR_bowtie_password. Declare matching `variable "bowtie_username" {}` and
# `variable "bowtie_password" {}` blocks marked `sensitive = true`.

provider "bowtie" {
  host     = "https://bowtie.example.com"
  username = var.bowtie_username
  password = var.bowtie_password
}

# A development controller with a self-signed certificate.

provider "bowtie" {
  host     = "https://bt0.dev.example.com"
  insecure = true
}

# A controller whose certificate is issued by a private certificate authority.

provider "bowtie" {
  host      = "https://bowtie.internal.example.com"
  ca_bundle = file("/etc/ssl/certs/internal-ca.pem")
}
```

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `ca_bundle` (String) A PEM-encoded CA bundle (inline contents or a path to a file) used to verify the Controller's TLS certificate, for Controllers issued by a private certificate authority. Honors the `BOWTIE_CA_BUNDLE` environment variable if set.
- `host` (String) The Bowtie HTTP Controller endpoint. Honors the `BOWTIE_HOST` environment variable if set. Example: `https://bowtie.example.com`
- `insecure` (Boolean) Skip TLS certificate verification when connecting to the Controller. Honors the `BOWTIE_INSECURE` environment variable if set. Intended for development controllers with self-signed certificates; do not enable against production.
- `lazy_authentication` (Boolean) By default, the provider will authenticate to the Bowtie API just in time (or lazily) which permits use cases like creating Controllers in Terraform before using their API endpoints. Set this variable to `false` if you instead want to authenticate at the time the provider is configured - for example, to catch authentication errors up-front before starting an `apply` or `plan`.
- `password` (String, Sensitive) The service account's password. Supply it from a secrets manager via the `BOWTIE_PASSWORD` environment variable rather than in version-controlled Terraform configuration. Honors the `BOWTIE_PASSWORD` environment variable if set.
- `tagged_locations` (Boolean) Control whether the provider will send policy resource locations using the new tagged type format or legacy format.
- `username` (String) The login name (username or email) of the Bowtie account Terraform authenticates as. Use a dedicated service account scoped to the least privilege it needs, not a human administrator. Honors the `BOWTIE_USERNAME` environment variable, which is the recommended way to supply it.
