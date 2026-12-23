data "bowtie_site" "corp" {
  name = "Corporate"
}

resource "bowtie_site_range" "lab" {
  site_id    = data.bowtie_site.corp.id
  name       = "Lab"
  ipv4_range = "10.20.0.0/16"
}
