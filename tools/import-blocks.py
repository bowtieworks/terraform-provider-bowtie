#!/usr/bin/env python3
"""Print Terraform import blocks for the objects on a Bowtie Controller.

This only reads from the Controller. It takes the same environment variables as
the provider: BOWTIE_HOST, BOWTIE_USERNAME, BOWTIE_PASSWORD, BOWTIE_CA_BUNDLE
(a file path) and BOWTIE_INSECURE.

    python3 import-blocks.py > imports.tf
    terraform plan -generate-config-out=generated.tf
"""

import argparse
import http.cookiejar
import json
import os
import re
import ssl
import sys
import urllib.error
import urllib.request

DEFAULT_TYPES = [
    "bowtie_site",
    "bowtie_site_range",
    "bowtie_collection",
    "bowtie_resource",
    "bowtie_resource_group",
    "bowtie_group",
    "bowtie_device_group",
    "bowtie_policy",
    "bowtie_route_exclusion",
    "bowtie_dns",
    "bowtie_dns_block_list",
]

# People, devices and Controllers often come from somewhere else, such as an
# identity provider, so they are only listed on request.
OPTIONAL_TYPES = [
    "bowtie_user",
    "bowtie_group_membership",
    "bowtie_device_group_membership",
    "bowtie_controller",
]


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Controller:
    def __init__(self, host, username, password, context):
        self.base = host.rstrip("/") + "/-net/api/v0"
        self.opener = urllib.request.build_opener(
            urllib.request.HTTPSHandler(context=context),
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
            NoRedirect(),
        )
        try:
            self.request("/user/login", {"email": username, "password": password})
        except urllib.error.HTTPError as error:
            # A successful sign-in redirects to a page meant for browsers.
            if error.code != 303:
                raise

    def request(self, path, body=None):
        request = urllib.request.Request(
            self.base + path,
            data=None if body is None else json.dumps(body).encode(),
            headers={"Content-Type": "application/json"},
        )
        with self.opener.open(request, timeout=30) as response:
            return response.read()

    def get(self, *paths):
        """Read the first path that exists; older Controllers use other spellings."""
        for path in paths[:-1]:
            try:
                return json.loads(self.request(path))
            except urllib.error.HTTPError as error:
                if error.code != 404:
                    raise
        return json.loads(self.request(paths[-1]))


def by_id(objects):
    return sorted((objects or {}).values(), key=lambda item: item["id"])


def find_objects(controller, types):
    """Yield (resource type, name, import ID) for every requested object."""
    organization = controller.get("/organization")
    access = controller.get("/policy")
    resource_groups = access.get("resource_groups") or {}

    for site in organization.get("sites") or []:
        yield "bowtie_site", site["name"], site["id"]
        for family in ("routeable_ranges_v4", "routeable_ranges_v6"):
            for item in site.get(family) or []:
                name = f"{site['name']} {item.get('name') or item['range']}"
                yield "bowtie_site_range", name, f"{site['id']}:{item['id']}"

    for item in by_id(controller.get("/collection/", "/collection")):
        yield "bowtie_collection", item["name"], item["id"]
    for item in by_id(access.get("resources")):
        yield "bowtie_resource", item["name"], item["id"]
    for item in by_id(resource_groups):
        yield "bowtie_resource_group", item["name"], item["id"]

    groups = by_id(controller.get("/group"))
    for item in groups:
        yield "bowtie_group", item["name"], item["id"]
    device_groups = by_id(controller.get("/device_group/", "/device_group"))
    for item in device_groups:
        yield "bowtie_device_group", item["name"], item["id"]

    policies = by_id(access.get("policies"))
    for item in sorted(policies, key=lambda policy: policy.get("order") or 0):
        target = resource_groups.get(item["dest"], {}).get("name", "unknown")
        yield "bowtie_policy", f"{item['action']} {target}", item["id"]

    for item in by_id(controller.get("/route_exclusion/", "/route_exclusion")):
        yield "bowtie_route_exclusion", item["name"], item["id"]
    for item in by_id(organization.get("dns")):
        yield "bowtie_dns", item["name"], item["id"]
    for item in by_id(controller.get("/dns_block_list")):
        if not item.get("upstream"):
            print(
                f"Skipped DNS block list {item['name']!r}: the provider only "
                "manages lists that have an upstream URL.",
                file=sys.stderr,
            )
            continue
        yield "bowtie_dns_block_list", item["name"], item["id"]

    for item in groups:
        yield "bowtie_group_membership", item["name"], item["id"]
    for item in device_groups:
        yield "bowtie_device_group_membership", item["name"], item["id"]
    if "bowtie_user" in types:
        for item in by_id(controller.get("/users")):
            yield "bowtie_user", item.get("email") or item["name"], item["id"]
    if "bowtie_controller" in types:
        for item in controller.get("/organization/controller")["controllers"]:
            yield "bowtie_controller", item["public_address"], item["id"]


def label(name, taken):
    """Turn a name into a Terraform label that is not already in use."""
    base = re.sub(r"[^a-z0-9]+", "_", name.lower()).strip("_") or "unnamed"
    if base[0].isdigit():
        base = "_" + base
    candidate, number = base, 2
    while candidate in taken:
        candidate, number = f"{base}_{number}", number + 1
    taken.add(candidate)
    return candidate


def tls_context():
    context = ssl.create_default_context(
        cafile=os.environ.get("BOWTIE_CA_BUNDLE") or None
    )
    if os.environ.get("BOWTIE_INSECURE", "").lower() in ("1", "t", "true"):
        context.check_hostname = False
        context.verify_mode = ssl.CERT_NONE
    return context


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument(
        "--type",
        action="append",
        choices=DEFAULT_TYPES + OPTIONAL_TYPES,
        help="list only this resource type; repeat for more "
        "(default: everything except users, memberships and Controllers)",
    )
    types = parser.parse_args().type or DEFAULT_TYPES

    missing = [
        name
        for name in ("BOWTIE_HOST", "BOWTIE_USERNAME", "BOWTIE_PASSWORD")
        if not os.environ.get(name)
    ]
    if missing:
        sys.exit("Set " + ", ".join(missing) + " first.")

    try:
        controller = Controller(
            os.environ["BOWTIE_HOST"],
            os.environ["BOWTIE_USERNAME"],
            os.environ["BOWTIE_PASSWORD"],
            tls_context(),
        )
        found = [item for item in find_objects(controller, types) if item[0] in types]
    except urllib.error.HTTPError as error:
        sys.exit(f"The Controller answered {error.code} for {error.url}")
    except urllib.error.URLError as error:
        sys.exit(f"Cannot reach the Controller: {error.reason}")

    taken = {}
    for kind, name, identifier in found:
        address = f"{kind}.{label(name, taken.setdefault(kind, set()))}"
        print(f'import {{\n  to = {address}\n  id = "{identifier}"\n}}\n')
    print(f"Found {len(found)} objects.", file=sys.stderr)


if __name__ == "__main__":
    main()
