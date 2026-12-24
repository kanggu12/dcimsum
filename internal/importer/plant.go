package importer

import "fmt"

// objectDevices ties the cooling units and UPSes of the plan to the devices they stand for. The
// room objects are made before the devices, so the tie comes in a step of its own after them. Only
// an object this import made is tied: one there already is left as it is, as the step that makes
// them leaves it, and one that could not be made was a problem noted then.
func (a *applier) objectDevices(d *Document) error {
	for _, o := range d.RoomObjects {
		if o.Device == "" {
			continue
		}
		key := fmt.Sprintf("%s/%s %s at %d,%d", o.Site, o.Room, o.Kind, o.XMM, o.YMM)
		id, made := a.madeObjects[o.made()]
		if !made {
			continue
		}
		device, err := a.deviceID("room_object", key, "device", o.Device)
		if err != nil {
			return err
		}
		// A device that is not there was noted as a problem by deviceID.
		if device == 0 {
			continue
		}
		was, err := a.st.GetRoomObject(a.ctx, a.tx, id)
		if err != nil {
			return err
		}
		in := was.RoomObjectInput
		in.DeviceID, in.Probe = &device, o.Probe
		if err := a.try(func() error { return a.st.UpdateRoomObject(a.ctx, a.tx, id, was.Version, &in) }); err != nil {
			if err := a.fail("room_object", key, err); err != nil {
				return err
			}
			continue
		}
		if err := a.env.Audit(a.tx, "room_object", "update", id, key, was.RoomObjectInput, in); err != nil {
			return err
		}
	}
	return nil
}

// made is how an object made by this import is found again: by all that tells it from another.
func (o RoomObject) made() string {
	return fmt.Sprintf("%s/%s %s %q at %d,%d", o.Site, o.Room, o.Kind, o.Label, o.XMM, o.YMM)
}
