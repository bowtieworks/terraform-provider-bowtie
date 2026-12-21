# Once the Controller has joined, import it as a `bowtie_controller` to manage
# its settings.
resource "bowtie_controller_approval" "east" {
  # Copy this from the new Controller's own log.
  public_key_fingerprint = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
  wait_for               = "15m"
}
