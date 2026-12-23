# Report the devices that are waiting for a decision.
data "bowtie_devices" "pending" {
  state = "pending"
}

output "pending_devices" {
  value = { for device in data.bowtie_devices.pending.devices : device.id => device.name }
}
