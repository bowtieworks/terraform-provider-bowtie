resource "bowtie_device_approval" "build_server" {
  device_id = "00000000-0000-0000-0000-000000000000"

  # Refuse the device if it holds any other key.
  public_key_fingerprint = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
}
