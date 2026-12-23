---
page_title: "Manage an existing deployment"
description: |-
  Bring a Bowtie deployment that was set up in the Control Plane under Terraform without recreating it.
---

# Manage an existing deployment

You can bring a Bowtie deployment that was set up in the Control Plane under Terraform without recreating it. Terraform reads your current settings, writes the matching configuration, and from then on changes only what you edit.

You need Terraform 1.5 or later, Python 3, and an account on the Controller for Terraform to use. See [Authentication](https://registry.terraform.io/providers/bowtieworks/bowtie/latest/docs#authentication).

!> After you import an object, removing it from your configuration deletes it from Bowtie. See [Stop managing an object](#stop-managing-an-object) before you remove anything.

## 1. Connect to your Controller

Create an empty directory with this `main.tf`:

```terraform
terraform {
  required_providers {
    bowtie = {
      source  = "bowtieworks/bowtie"
      version = "~> 0.8"
    }
  }
}

provider "bowtie" {}
```

Set the address and credentials in your shell, then run `terraform init`:

```shell
export BOWTIE_HOST=https://bowtie.example.com
export BOWTIE_USERNAME=terraform@example.com
read -rs BOWTIE_PASSWORD && export BOWTIE_PASSWORD
terraform init
```

## 2. List what you have

Download [`import-blocks.py`](https://github.com/bowtieworks/terraform-provider-bowtie/blob/main/tools/import-blocks.py) and run it. It reads from the Controller, changes nothing, and prints one import block for each object:

```shell
python3 import-blocks.py > imports.tf
```

It covers sites, site ranges, collections, resources, resource groups, user groups, device groups, policies, route exclusions, managed DNS, and DNS block lists.

To start small, choose the types you want. Use the same option to add users, group memberships, or Controllers, which the script leaves out by default:

```shell
python3 import-blocks.py --type bowtie_resource --type bowtie_resource_group --type bowtie_policy > imports.tf
```

If your identity provider manages users and groups, leave their memberships there.

## 3. Generate the configuration

```shell
terraform plan -generate-config-out=generated.tf
```

Check the summary at the end of the plan. Everything should be imported, with nothing to add, change, or destroy:

```text
Plan: 19 to import, 0 to add, 0 to change, 0 to destroy.
```

If the plan shows a change, edit `generated.tf` to match the Controller before you continue.

## 4. Import

```shell
terraform apply
```

This records the objects in the Terraform state. Run `terraform plan` again to confirm that there are no changes, then delete `imports.tf`.

## 5. Make it easier to maintain

The generated file is a starting point. Before you build on it:

- Replace IDs with references, so that Terraform knows which objects depend on each other. For example, change `dest = "ede69d02-..."` to `dest = bowtie_resource_group.internal_tools.id`.
- Remove attributes that are set to `null`.
- Protect objects that people rely on with [`prevent_destroy`](https://developer.hashicorp.com/terraform/language/meta-arguments/lifecycle#prevent_destroy).
- Keep the [state in shared storage](https://developer.hashicorp.com/terraform/language/state/remote) if more than one person runs Terraform.

Run `terraform plan` after each change. It should still show no changes.

## Changes made in the Control Plane

People can keep using the Control Plane. When someone changes an imported object there, the next `terraform plan` shows the difference. Update your configuration to keep the change, or apply to undo it.

Terraform doesn't see objects that someone adds in the Control Plane. Run the script again to find them, and import the ones you want to manage.

## Refer to objects you do not manage

You don't have to import everything. Look up an object by name to use it in your configuration:

```terraform
data "bowtie_group" "engineering" {
  name = "Engineering"
}

data "bowtie_resource_group" "internal_tools" {
  name = "Internal tools"
}

resource "bowtie_policy" "engineering_access" {
  source = {
    user_group = data.bowtie_group.engineering.id
  }
  dest   = data.bowtie_resource_group.internal_tools.id
  action = "Accept"
}
```

## Stop managing an object

To take an object out of Terraform and leave it in Bowtie, replace its `resource` block with a `removed` block, then apply. This needs Terraform 1.7 or later:

```terraform
removed {
  from = bowtie_policy.engineering_access

  lifecycle {
    destroy = false
  }
}
```

With an earlier version, run `terraform state rm` for the object, then delete its `resource` block.

## Limits

- DNS block lists with pasted contents can't be managed. The script skips them and tells you which ones.
- Terraform calls configuration generation experimental, so review the generated file before you rely on it.
