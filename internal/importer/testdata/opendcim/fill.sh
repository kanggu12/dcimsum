#!/bin/bash
# Installs a throwaway openDCIM and fills it with a small, made-up data center, through openDCIM's
# own pages and API as a person and a script would. It runs in a container of the openDCIM image on
# the compose project's network (see README.md):
#
#   docker compose build && docker compose run --rm fill
#
# Every name, address and serial is made up; the addresses are from 10.0.0.0/8.
set -euo pipefail

OLD=http://opendcim-old
WEB=http://opendcim
ADMIN=dcim:dcim-admin-2601

# say reports a step on the error stream, so that a run shows how far it went.
say() { printf '%s\n' "$*" >&2; }

# page posts a form to a page of openDCIM as the admin, field by field as its form sends them.
page() {
	local path=$1
	shift
	local args=()
	for f in "$@"; do args+=(--data-urlencode "$f"); done
	curl -fsS -u "$ADMIN" -o /dev/null "${args[@]}" "$WEB/$path"
}

# api sends a request to openDCIM's API as the admin and prints the answer.
api() {
	local method=$1 path=$2
	shift 2
	local args=()
	for f in "$@"; do args+=(--data-urlencode "$f"); done
	# A space in a path, as in a model's name, is written as the browser writes it.
	curl -fsS -u "$ADMIN" -X "$method" "${args[@]}" "$WEB/api/v1/${path// /%20}"
}

# id prints the id of the object of a list whose field has a value: id LIST FIELD VALUE IDFIELD.
# Case does not count: openDCIM writes device names in capitals by default.
id() {
	api GET "$1" | php -r '
		$j = json_decode(stream_get_contents(STDIN), true);
		foreach ($j[$argv[1]] as $o) {
			if (strcasecmp((string) $o[$argv[2]], $argv[3]) === 0) { echo $o[$argv[4]]; exit(0); }
		}
		fwrite(STDERR, "no $argv[1] with $argv[2] $argv[3]\n");
		exit(1);' "$1" "$2" "$3" "$4"
}

# devid prints the id of the device of a name in a cabinet: two cabinets can have one of the same.
devid() {
	api GET "device?Cabinet=$1" | php -r '
		$j = json_decode(stream_get_contents(STDIN), true);
		foreach ($j["device"] as $o) {
			if (strcasecmp($o["Label"], $argv[1]) === 0) { echo $o["DeviceID"]; exit(0); }
		}
		fwrite(STDERR, "no device $argv[1]\n");
		exit(1);' "$2"
}

# install runs an installer until openDCIM's home page opens instead of sending to it. It makes a new
# database a step at a time and upgrades one a version at a time, and a page load does one of those.
install() {
	local base=$1
	for _ in $(seq 1 10); do
		curl -sS -u "$ADMIN" -o /dev/null "$base/install.php" || true
		if [ "$(curl -sS -u "$ADMIN" -o /dev/null -w '%{http_code}' "$base/index.php")" = 200 ]; then
			return 0
		fi
	done
	say "the installer at $base did not finish"
	return 1
}

say "Making the database with openDCIM 23.04, and upgrading it with 26.01"
until curl -fsS -o /dev/null -u "$ADMIN" "$OLD/heartbeat.html"; do sleep 1; done
install "$OLD"
until curl -fsS -o /dev/null -u "$ADMIN" "$WEB/heartbeat.html"; do sleep 1; done
install "$WEB"

say "Accounts: reader may read, and gets an API key; so does the admin"
page usermgr.php action=Create PersonID= UserID=reader LastName=Reader FirstName=Read ReadAccess=on NewKey=on
page usermgr.php "action=Update" "PersonID=$(id people UserID dcim PersonID)" UserID=dcim LastName=Administrator FirstName=Emergency \
	ReadAccess=on WriteAccess=on DeleteAccess=on ContactAdmin=on BulkOperations=on SiteAdmin=on NewKey=on

say "Data centers, zones, rows and power panels"
page datacenter.php action=Create datacenterid=0 name=DC-North countryCode=US squarefootage=4000 \
	"deliveryaddress=Building 4, 1 Example Way" administrator= drawingfilename= maxkw=400 container=0 x=0 y=0
page datacenter.php action=Create datacenterid=0 name=DC-South countryCode=US squarefootage=600 \
	"deliveryaddress=2 Example Street" administrator= drawingfilename= maxkw=60 container=0 x=0 y=0
north=$(id datacenter Name DC-North DataCenterID)
south=$(id datacenter Name DC-South DataCenterID)
page zone.php action=Create zoneid=0 "description=Hall A" "datacenterid=$north" x1=10 y1=10 x2=400 y2=200 mapzoom=100
page zone.php action=Create zoneid=0 "description=Hall B" "datacenterid=$north" x1=10 y1=220 x2=400 y2=400 mapzoom=100
hallA=$(id zone Description "Hall A" ZoneID)
hallB=$(id zone Description "Hall B" ZoneID)
page cabrow.php action=Create cabrowid=0 "name=Row A" "datacenterid=$north" "zoneid=$hallA"
page cabrow.php action=Create cabrowid=0 "name=Row B" "datacenterid=$north" "zoneid=$hallB"
rowA=$(id cabrow Name "Row A" CabRowID)
rowB=$(id cabrow Name "Row B" CabRowID)
for p in "PP-N1 225 208" "PP-N2 225 208" "PP-S1 100 400"; do
	read -r label main volts <<<"$p"
	page power_panel.php action=Create PanelID=0 "PanelLabel=$label" NumberOfPoles=42 "MainBreakerSize=$main" "PanelVoltage=$volts" \
		NumberScheme=Sequential ParentPanelID=0 ParentBreakerName= PanelIPAddress= TemplateID=0 MapDataCenterID=0 MapX1=0 MapX2=0 MapY1=0 MapY2=0
done
ppN1=$(id powerpanel PanelLabel PP-N1 PanelID)
ppN2=$(id powerpanel PanelLabel PP-N2 PanelID)
ppS1=$(id powerpanel PanelLabel PP-S1 PanelID)

say "Cabinets"
# A01 to A03 stand in Row A, side by side on the drawing (60 pixels apart) with their fronts to the
# top; A03 is numbered from the top. B01 is in Row B and turned the other way. S01 and S02 are in a
# data center with no zones or rows.
api PUT cabinet "DataCenterID=$north" Location=A01 CabinetHeight=42 "ZoneID=$hallA" "CabRowID=$rowA" MaxKW=8 MaxWeight=1500 \
	MapX1=40 MapY1=40 MapX2=100 MapY2=160 FrontEdge=Top U1Position=Bottom "Model=Rack 42U 600x1200" "Notes=Network and servers" >/dev/null
api PUT cabinet "DataCenterID=$north" Location=A02 CabinetHeight=42 "ZoneID=$hallA" "CabRowID=$rowA" MaxKW=12 MaxWeight=2000 \
	MapX1=100 MapY1=40 MapX2=160 MapY2=160 FrontEdge=Top U1Position=Bottom >/dev/null
api PUT cabinet "DataCenterID=$north" Location=A03 CabinetHeight=48 "ZoneID=$hallA" "CabRowID=$rowA" MaxKW=8 MaxWeight=0 \
	MapX1=160 MapY1=40 MapX2=220 MapY2=160 FrontEdge=Top U1Position=Top >/dev/null
api PUT cabinet "DataCenterID=$north" Location=B01 CabinetHeight=42 "ZoneID=$hallB" "CabRowID=$rowB" MaxKW=6 MaxWeight=1200 \
	MapX1=40 MapY1=260 MapX2=100 MapY2=380 FrontEdge=Bottom U1Position=Bottom >/dev/null
api PUT cabinet "DataCenterID=$south" Location=S01 CabinetHeight=24 MaxKW=3 MaxWeight=800 >/dev/null
api PUT cabinet "DataCenterID=$south" Location=S02 CabinetHeight=42 >/dev/null
A01=$(id cabinet Location A01 CabinetID)
A02=$(id cabinet Location A02 CabinetID)
A03=$(id cabinet Location A03 CabinetID)
B01=$(id cabinet Location B01 CabinetID)
S01=$(id cabinet Location S01 CabinetID)

say "Manufacturers and device templates"
for m in Dell Arista APC Supermicro Panduit; do api PUT "manufacturer/$m" >/dev/null; done
dell=$(id manufacturer Name Dell ManufacturerID)
arista=$(id manufacturer Name Arista ManufacturerID)
apc=$(id manufacturer Name APC ManufacturerID)
smc=$(id manufacturer Name Supermicro ManufacturerID)
panduit=$(id manufacturer Name Panduit ManufacturerID)
api PUT "devicetemplate/PowerEdge R660" "ManufacturerID=$dell" Height=1 Weight=42 Wattage=700 DeviceType=Server PSCount=2 NumPorts=4 >/dev/null
api PUT "devicetemplate/SYS-821GE-TNHR" "ManufacturerID=$smc" Height=8 Weight=300 Wattage=6000 DeviceType=Server PSCount=4 NumPorts=2 >/dev/null
api PUT "devicetemplate/DCS-7050SX3-48YC8" "ManufacturerID=$arista" Height=1 Weight=22 Wattage=400 DeviceType=Switch PSCount=2 NumPorts=8 >/dev/null
api PUT "devicetemplate/PowerEdge MX7000" "ManufacturerID=$dell" Height=7 Weight=180 Wattage=900 DeviceType=Chassis PSCount=2 NumPorts=0 ChassisSlots=8 RearChassisSlots=0 >/dev/null
api PUT "devicetemplate/PowerEdge MX750c" "ManufacturerID=$dell" Height=1 Weight=15 Wattage=600 DeviceType=Server PSCount=0 NumPorts=2 >/dev/null
api PUT "devicetemplate/CP24BLY" "ManufacturerID=$panduit" Height=1 Weight=2 Wattage=0 "DeviceType=Patch Panel" PSCount=0 NumPorts=4 >/dev/null
api PUT "devicetemplate/AP8941" "ManufacturerID=$apc" Height=0 Weight=8 Wattage=0 DeviceType=CDU PSCount=8 NumPorts=0 >/dev/null
r660=$(id devicetemplate Model "PowerEdge R660" TemplateID)
gpu=$(id devicetemplate Model SYS-821GE-TNHR TemplateID)
sw=$(id devicetemplate Model DCS-7050SX3-48YC8 TemplateID)
mx=$(id devicetemplate Model "PowerEdge MX7000" TemplateID)
blade=$(id devicetemplate Model "PowerEdge MX750c" TemplateID)
patch=$(id devicetemplate Model CP24BLY TemplateID)
pdu=$(id devicetemplate Model AP8941 TemplateID)

say "Devices"
# tpl prints the fields the device page fills in from a template when one is picked (its script
# asks for the template and sets height, ports, watts, weight, power supplies and slots).
tpl() {
	[ "$1" = 0 ] && return 0
	api GET "devicetemplate/$1" | php -r '
		$t = json_decode(stream_get_contents(STDIN), true)["template"];
		printf("Height=%d\nPorts=%d\nNominalWatts=%d\nWeight=%d\nPowerSupplyCount=%d\nChassisSlots=%d\nRearChassisSlots=%d\n",
			$t["Height"], $t["NumPorts"], $t["Wattage"], $t["Weight"], $t["PSCount"], $t["ChassisSlots"], $t["RearChassisSlots"]);'
}
# device adds a device on its page, as the form "Add device" does once a template is picked:
# device CABINET LABEL TEMPLATE FIELD=VALUE... (TEMPLATE 0 for none). A field given after the
# template's is the one the page takes.
device() {
	local cab=$1 label=$2 t=$3
	shift 3
	local from=()
	mapfile -t from < <(tpl "$t")
	page devices.php action=Create DeviceID=0 "CabinetID=$cab" "Label=$label" "TemplateID=$t" "${from[@]}" "$@"
}
device "$A01" nrth-sw01 "$sw" DeviceType=Switch Position=42 Status=Production PrimaryIP=10.10.0.2 SerialNo=SN-SW-0001 AssetTag=AT-1001
device "$A01" nrth-pp01 "$patch" "DeviceType=Patch Panel" Position=41 Status=Production
device "$A01" nrth-r660-01 "$r660" DeviceType=Server Position=10 Status=Production PrimaryIP=10.10.1.11 \
	SerialNo=SN-R660-0001 AssetTag=AT-1002 "Notes=Build server"
device "$A01" nrth-r660-02 "$r660" DeviceType=Server Position=11 Status=Reserved PrimaryIP=nrth-r660-02.example.net
device "$A01" nrth-shelf01 0 DeviceType=Appliance Position=12 Height=1 Status=Production HalfDepth=on BackSide=on
# The PDUs hang in the back of the cabinet, in no unit; their outlets are their power ports.
device "$A01" nrth-pdu-a1 "$pdu" DeviceType=CDU Position=0 Status=Production PrimaryIP=10.10.0.21 \
	"PanelID=$ppN1" BreakerSize=3 PanelPole=1 InputAmperage=30
device "$A01" nrth-pdu-b1 "$pdu" DeviceType=CDU Position=0 Status=Production PrimaryIP=10.10.0.22 \
	"PanelID=$ppN2" BreakerSize=1 PanelPole=2 InputAmperage=32
device "$A02" nrth-mx01 "$mx" DeviceType=Chassis Position=20 Status=Production SerialNo=SN-MX-0001
device "$A02" nrth-gpu01 "$gpu" DeviceType=Server Position=30 Status=Test PrimaryIP=10.10.2.31 SerialNo=SN-GPU-0001
device "$A03" nrth-r660-03 "$r660" DeviceType=Server Position=5 Status=Development PrimaryIP=10.10.1.13
device "$A03" nrth-kvm01 0 DeviceType=Appliance Position=10 Height=1 Ports=1 PowerSupplyCount=1 Status=Production
device "$B01" nrth-pp02 "$patch" "DeviceType=Patch Panel" Position=40 Status=Production
device "$B01" nrth-stor01 0 "DeviceType=Storage Array" Position=5 Height=2 Status=Production PrimaryIP=10.10.3.41 Ports=2 PowerSupplyCount=2 Weight=60
# A name a device in another cabinet has: openDCIM allows it.
device "$B01" nrth-r660-01 "$r660" DeviceType=Server Position=20 Status=Production
device "$S01" sth-srv01 "$r660" DeviceType=Server Position=5 Status=Production PrimaryIP=10.20.1.11 SerialNo=SN-R660-0101
device "$S01" sth-pdu1 "$pdu" DeviceType=CDU Position=0 Status=Production \
	"PanelID=$ppS1" BreakerSize=2 PanelPole=3 InputAmperage=16
device "$S01" sth-spare01 "$r660" DeviceType=Server Position=8 Status=Spare

# The two blades of the chassis, in its first two slots.
mx01=$(id device Label nrth-mx01 DeviceID)
device "$A02" nrth-mx01-b1 "$blade" "ParentDevice=$mx01" DeviceType=Server Position=1 Status=Production PrimaryIP=10.10.4.1
device "$A02" nrth-mx01-b2 "$blade" "ParentDevice=$mx01" DeviceType=Server Position=2 Status=Production PrimaryIP=10.10.4.2

say "Moving a spare to the storage room"
spare=$(id device Label sth-spare01 DeviceID)
mapfile -t from < <(tpl "$r660")
page devices.php action=Update "DeviceID=$spare" CabinetID=-1 Label=sth-spare01 "TemplateID=$r660" "${from[@]}" DeviceType=Server Position=8 Status=Spare

say "Colours, connectors and port names"
# The route takes the name from the form, not from the path.
api PUT colorcode/Blue Name=Blue "DefaultNote=Servers" >/dev/null
api PUT colorcode/Yellow Name=Yellow "DefaultNote=Uplinks" >/dev/null
blue=$(id colorcode Name Blue ColorID)
yellow=$(id colorcode Name Yellow ColorID)
api PUT mediaconnectors name=LC >/dev/null
api PUT mediaconnectors name=RJ45 >/dev/null
lc=$(api GET mediaconnectors | php -r '$j=json_decode(stream_get_contents(STDIN),true); foreach($j["mediaconnectors"] as $c){ if($c["ConnectorType"]==="LC"){ echo $c["ConnectorID"]; } }')

say "Network connections"
sw01=$(id device Label nrth-sw01 DeviceID)
pp01=$(id device Label nrth-pp01 DeviceID)
pp02=$(id device Label nrth-pp02 DeviceID)
r1=$(devid "$A01" nrth-r660-01)
r2=$(id device Label nrth-r660-02 DeviceID)
gpu01=$(id device Label nrth-gpu01 DeviceID)
stor=$(id device Label nrth-stor01 DeviceID)
b1=$(id device Label nrth-mx01-b1 DeviceID)
# connect joins two ports with the port's own form of the API: connect DEVICE PORT LABEL OTHER PORT [FIELD=VALUE...]
connect() {
	local dev=$1 port=$2 label=$3 other=$4 otherport=$5
	shift 5
	api PUT deviceport "DeviceID=$dev" "PortNumber=$port" "Label=$label" "ConnectedDeviceID=$other" "ConnectedPort=$otherport" "$@" >/dev/null
}
# The switch's ports get the names the switch uses.
for n in 1 2 3 4 5 6 7 8; do api PUT deviceport "DeviceID=$sw01" "PortNumber=$n" "Label=Ethernet$n" >/dev/null; done
connect "$r1" 1 Port1 "$sw01" 1 "ColorID=$blue" "Notes=Cable C-0001"
connect "$r2" 1 Port1 "$sw01" 2 "ColorID=$blue"
connect "$b1" 1 Port1 "$sw01" 4 "ColorID=$blue"
connect "$gpu01" 1 Port1 "$sw01" 5 "ColorID=$yellow" "ConnectorID=$lc"
# From the switch through two patch panels to the storage: front of nrth-pp01, its rear to the rear
# of nrth-pp02, and its front to the storage.
connect "$sw01" 3 Ethernet3 "$pp01" 1 "ColorID=$yellow"
connect "$pp01" -1 Port1 "$pp02" -1 "ConnectorID=$lc" "Notes=Trunk A01-B01"
connect "$pp02" 1 Port1 "$stor" 1
# A port with nothing at the other end in openDCIM's sense: the switch's last port is labelled only.
api PUT deviceport "DeviceID=$sw01" PortNumber=8 Label=Ethernet8 "Notes=Spare uplink" >/dev/null

say "Power connections"
pa1=$(id device Label nrth-pdu-a1 DeviceID)
pb1=$(id device Label nrth-pdu-b1 DeviceID)
ps1=$(id device Label sth-pdu1 DeviceID)
srv=$(id device Label sth-srv01 DeviceID)
# power plugs a power supply into an outlet: power DEVICE SUPPLY PDU OUTLET
power() {
	api POST "powerport/$1" "DeviceID=$1" "PortNumber=$2" "ConnectedDeviceID=$3" "ConnectedPort=$4" >/dev/null
}
power "$r1" 1 "$pa1" 1
power "$r1" 2 "$pb1" 1
power "$r2" 1 "$pa1" 2
power "$r2" 2 "$pb1" 2
power "$sw01" 1 "$pa1" 3
power "$sw01" 2 "$pb1" 3
power "$gpu01" 1 "$pa1" 4
power "$gpu01" 2 "$pb1" 4
power "$stor" 1 "$pa1" 5
power "$srv" 1 "$ps1" 1

say "Done"
