data "bowtie_device" "build_server" {
  serial = "C02XK0AAJGH5"
}

resource "bowtie_device_group" "servers" {
  name = "Servers"
}

resource "bowtie_device_group_membership" "servers" {
  group_id = bowtie_device_group.servers.id
  devices  = [data.bowtie_device.build_server.id]
}
