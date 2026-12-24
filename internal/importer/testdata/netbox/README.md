# Recorded NetBox answers

`answers.json` holds the answers a NetBox 4.7.7 (netbox-docker 5.1.2) gave to the requests the
NetBox reader makes with a page size of 50: the status page and every page of each list, keyed by
the path and the query (the query sorted). The NetBox's address in the answers was rewritten to
`http://netbox.example`, and the status page's host name to `netbox`. The rack list was recorded
before the reader asked for `desc_units`; that field was added to it afterwards as `false` for every
rack, which is what the NetBox has for them (none of its racks is numbered from the top, the added
one included). The device list was recorded before the reader asked for `parent_device` and
`device_bay_count`; they were added afterwards as `null` and `0` for every device, as none of the
demo data's devices is or has a chassis. The device types and the racks were recorded before the
reader asked for `weight`, `max_weight` and `weight_unit`; they were added afterwards as `null`, as
none of the demo data has one. The device types were recorded before the reader asked for
`end_of_life`, the day a type is no longer supported, which NetBox 4.7 has; it was added afterwards
as `null` to every type, as none of the demo data has one. They were also recorded before it asked for
`part_number`, `subdevice_role` and `airflow`; those were added afterwards from the demo data's table
`dcim_devicetype`, and are empty and `null` for the two types that were added to it. The front ports and the rear ports,
which the reader asked for later, were not recorded: their pages are made from the demo data's
tables `dcim_frontport`, `dcim_rearport` and `dcim_portmapping`, in the form NetBox 4.7 answers
them (the fields the reader asks for, each device nested as in the other answers, the ports of a
device in the order of their names) in pages of 50 with NetBox's links. The tenants, and the tenant of each
rack and device, were asked for later still: they were added from the tables `tenancy_tenant`, `dcim_rack` and
`dcim_device` in the same way, and are `null` for what was added to the demo data. Nothing else was changed.

The data is NetBox's public demo data for 4.7 (netbox-demo-data, `sql/netbox-demo-v4.7.sql`,
MIT license, see `LICENSE`), with a few objects added through NetBox's own API so that the answers
also show what the demo data lacks. The added values are documentation examples (203.0.113.0/24):

- the location "Server room" in DM-Akron, its only location;
- the device types "ThinkSystem SR630" (1U) and "Half-U cable shelf" (0.5U);
- the server dmi01-akron-srv01 in the rack Comms closet, unit 6, with a serial, an asset tag, a
  tag, a primary IPv4 address, an out-of-band address, and a reserved address on another
  interface;
- the shelf dmi01-akron-shelf01 at unit 2.5, and the spare dmi01-akron-spare01 in no rack
  (status inventory);
- a cat6 cable of 3 m with a label and a colour from the server to dmi01-akron-sw01, and a planned
  cable of 150 cm with two ends on each side;
- the power panel "Panel A" with the feed "Feed A1", cabled to dmi01-akron-pdu01;
- the network 203.0.113.0/24 in the global table (scoped to DM-Akron) and again in the VRF Alpha;
- the rack "Bench rack" in Grinnells Lab, its units numbered from 3, with grin-bench-pdu01 at
  unit 3.

`custom_fields.json` holds what another NetBox 4.7.7 (netbox-docker 5.1.2), with nothing in it but what was made for
this through its API, answered to the lists of racks, devices, custom fields and custom field choice sets with the
fields that the reader asks for: a custom field of each of NetBox's thirteen types, a second URL that is no address of
the web, a choice of NetBox's own list of airports, and one of VLANs. Its address was rewritten as in `answers.json`,
whose racks and devices got an empty `custom_fields` afterwards and which has the two lists of custom fields empty, as
the demo data has none for them.
