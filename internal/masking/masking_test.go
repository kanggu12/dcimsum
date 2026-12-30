package masking

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// site is what a pretend installation has on record.
var site = Options{
	Known: []Known{
		{Name, "host", "gpu07"}, {Name, "host", "hq-gpu-08.hpc.acmelabs.co.kr"}, {Name, "host", "node1"}, {Name, "host", "sw-core-a"},
		{Name, "room", "Yeouido 3F"}, {Name, "room", "서울 2센터"}, {Name, "user", "hyunwoo"}, {Name, "account", "svc-inventory"},
		{Serial, "", "SGH724XKQP"}, {Serial, "", "7XK2M93"}, {Serial, "", "A-00417"}, {Address, "", "10.31.7.44"}, {Name, "name", "Project Nightjar"},
	},
	Keep: []string{"Dell Inc.", "PowerEdge R760", "AP8941", "7.10.30.00", "MQM8700"},
}

func one(form Form, text string) Result { return masked([]Piece{{Form: form, Text: text}}, site) }

func masked(pieces []Piece, o Options) Result {
	r, err := Mask(context.Background(), pieces, o)
	if err != nil {
		panic(err)
	}
	return r
}

// probed is a text as a section of what the probe prints.
func probed(section, text string) Result {
	return one(Probe, "@@dcimsum "+section+" 0 abc@@\n"+text+"\n@@dcimsum end 0 abc@@\n")
}

// Nothing that tells whose the machine is stays, however it is written, and what tells how the machine is does.
func TestNothingPrivateStays(t *testing.T) {
	for _, c := range []struct {
		name  string
		form  Form
		text  string
		gone  []string
		stays []string
	}{
		{"addresses", Plain, "a 10.31.7.44, b=172.20.1.9:443 [fd12:3456:789a:1::17]:22 fe80::e42:a1ff:feb2:c3d4%eth0 mask 255.255.254.0 to 0.0.0.0 lo 127.0.0.1 ::1",
			[]string{"10.31.7", "172.20.1", "fd12", "789a", "a1ff", "c3d4"}, []string{"255.255.254.0", "0.0.0.0", "127.0.0.1", "::1", ":443", "]:22", "%eth0"}},
		{"an address in other forms", Plain, "10.31.7.44 is ip-10-31-7-44 and 0a1f072c and 0x0A1F072C and 2c071f0a and 169805612 and 44.7.31.10.in-addr.arpa",
			[]string{"10-31-7-44", "0a1f072c", "0A1F072C", "2c071f0a", "169805612", "44.7.31.10"}, []string{"ip-", ".in-addr.arpa"}},
		{"versions", Plain, "Version: 10.2.14.3\nFirmware Version : 92.00.45.00\ndriver_version=5.4.0.12 v9.3.8.1 pkg-1.2.3.4-1.el9 2.1.0.7-ubuntu1",
			nil, []string{"10.2.14.3", "92.00.45.00", "5.4.0.12", "v9.3.8.1", "1.2.3.4-1.el9", "2.1.0.7-ubuntu1"}},
		{"MAC addresses", Plain, "0c:42:a1:b2:c3:d4 0C-42-A1-B2-C3-D5 0c42.a1b2.c3d6 0c42a1b2c3d7 enx0c42a1b2c3d8 12.66.161.178.195.212 0:c:42:a1:b2:d9 00:00:00:00:00:00 ff:ff:ff:ff:ff:ff",
			[]string{"b2:c3:d4", "B2-C3-D5", "a1b2.c3d6", "b2c3d7", "b2c3d8", "178.195.212", "a1:b2:d9"}, []string{"0c:42:a1", "0C-42-A1", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff"}},
		{"a MAC address backwards", Plain, "0c:42:a1:b2:c3:d4 d4:c3:b2:a1:42:0c d4c3b2a1420c", []string{"b2:c3:d4", "d4:c3:b2", "d4c3b2"}, nil},
		{"numbers of parts", Plain, "wwn 0x5000c500a1b2c3d4 naa.5000c500a1b2c3d5 50:00:c5:00:a1:b2:c3:d6 guid 0x0c42a10300b2c3d4 0c42:a103:00b2:c3d5 GPU-8f1d2c3b-aaaa-bbbb-cccc-0123456789ab eui.0025385b91b0a1c2",
			[]string{"a1b2c3d4", "a1b2c3d5", "b2:c3:d6", "00b2c3d4", "00b2:c3d5", "8f1d2c3b", "91b0a1c2"}, []string{"0x5000c50", "naa.5000c50", "GPU-", "eui."}},
		{"serial numbers", Plain, "Serial Number: PHLJ9264\nSN:CN7475164\nS/N XQ-2281-77\nserial=J30A4C9K Service Tag: 7XK2M93\n\tAsset Tag: A-00417\nidrac-7XK2M93, sgh724xkqp and SGH724XKQPA1",
			[]string{"PHLJ9264", "CN7475164", "XQ-2281", "J30A4C9K", "7XK2M93", "00417", "sgh724xkqp", "SGH724XKQP"}, []string{"Serial Number: ", "Service Tag: ", "idrac-"}},
		{"placeholders", Plain, "Serial Number: To Be Filled By O.E.M.\nSerial Number: Not Specified\nAsset Tag: N/A\nSerial Number: 00000000\nPart Number: M393A4K40DB3",
			nil, []string{"To Be Filled By O.E.M.", "Not Specified", "N/A", "00000000", "M393A4K40DB3"}},
		{"names", Plain, "gpu07 GPU07 gpu07-bmc GPU_07 gpu09 hq-gpu-08 hq_gpu_08 HQGPU08 hq-gpu-08.hpc.acmelabs.co.kr on sw-core-a in Yeouido 3F, 서울 2센터, for Project Nightjar (project-nightjar, projectNightjar) acmelabs",
			[]string{"gpu07", "GPU07", "gpu09", "hq-gpu", "hq_gpu", "HQGPU", "acmelabs", "sw-core", "Yeouido", "서울", "센터", "ightjar"}, []string{"-bmc", ".example.net"}},
		{"parts are no names", Plain, "NUMA node1 CPU(s): 0-31\n/sys/devices/system/node/node1/meminfo eth0 sda1 cpu0 nvme0n1 mlx5_0 vlan100",
			nil, []string{"node1 CPU", "node/node1", "eth0", "sda1", "cpu0", "nvme0n1", "mlx5_0", "vlan100"}},
		{"a name in bytes", Plain, hex.EncodeToString([]byte("gpu07")) + " 67:70:75:30:37 67 70 75 30 37 0x67 0x70 0x75 0x30 0x37 103.112.117.48.55 " + base64.StdEncoding.EncodeToString([]byte("gpu07")) + " " + base64.StdEncoding.EncodeToString([]byte("name: hq-gpu-08!")) + " 48514750553038 Yeouido%203F .1.3.6.1.4.1.9.5.103.112.117.48.55.1",
			[]string{"6770753037", "67:70:75:30:37", "67 70 75 30 37", "0x67 0x70", "103.112.117.48.55", "Z3B1MDc", "aHEtZ3B1", "4851475055", "Yeouido"}, nil},
		{"secrets", Plain, "password=hunter2 passwd: S3cr3t! --token abcd1234efgh secret \"q8w7e6r5\" community public snmp-server community blueSky RO api_key: 0f9e8d7c PSK=topsecret Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl ghp_abcdefghijklmnopqrstuvwxyz0123456789 $6$salt$abcdefghijklmnop/. mysql://app:dbpass@db1.corp.lan/x",
			[]string{"hunter2", "S3cr3t", "abcd1234", "q8w7e6r5", "blueSky", "0f9e8d7c", "topsecret", "eyJ", "ghp_", "$6$salt", "dbpass", "db1"}, []string{"password=[hidden]"}},
		{"keys", Plain, "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGZha2VrZXlmYWtla2V5ZmFrZWtleWZha2VrZXlmYWtl hyunwoo@laptop\nSHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU\nMD5:0c:42:a1:b2:c3:d4:0c:42:a1:b2:c3:d4:0c:42:a1:b2\n-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIUQ\nZmFrZQ==\n-----END CERTIFICATE-----\nafter",
			[]string{"AAAAC3", "hyunwoo", "laptop", "47DEQ", "0c:42:a1", "MIIBs", "ZmFrZQ"}, []string{"ssh-ed25519", "after", "BEGIN CERTIFICATE"}},
		{"people", Plain, "Contact: Jane Doe <jane.doe@acme.example>, +82-10-1234-5678 or 02-345-6789; session opened for user mkessler by admin; Accepted publickey for deploybot7 from 203.0.113.80 port 51122",
			[]string{"Jane", "jane.doe", "acme", "1234-5678", "345-6789", "mkessler", "deploybot7", "203.0.113.80"}, []string{"session opened for user ", "port 51122"}},
		{"links", Plain, "see https://wiki.corp.lan:8443/ops/gpu-farm?id=7 and http://grafana01/d/abc and https://www.kernel.org/doc/ and https://redfish.dmtf.org/schemas/v1/Chassis.json https://github.com/acme-private/tool ldap://dc1.ad.corp.lan ntp=time.corp.lan",
			[]string{"wiki", "corp.lan", "gpu-farm", "grafana01", "acme-private", "dc1"}, []string{"https://www.kernel.org/doc/", "https://redfish.dmtf.org/schemas/v1/Chassis.json", ":8443", "https://github.com/"}},
		{"names of a domain", Plain, "mirror.kaist.ac.kr storage-3.internal.acme.io lib.so config.json system.serial net.interfaces.mac libssl.so.3 foo.py kubernetes.io/hostname io.kubernetes.pod.name",
			[]string{"kaist", "storage-3", "acme"}, []string{"lib.so", "config.json", "net.interfaces.mac", "libssl.so.3", "foo.py", "kubernetes.io/hostname", "io.kubernetes.pod.name"}},
		{"another script", Plain, "위치 여의도 데이터센터 A열 3번, 温度 25°C 10µs Größe München", []string{"여의도", "데이터센터", "München"}, []string{"25°C", "10µs"}},

		{"JSON", JSON, `{"HostName":"node1","SerialNumber":"J30A4C9K","SKU":"7XK2M93","PartNumber":"0X1Y2Z","UUID":"4c4c4544-0058-4b10-8032-b7c04f4d3933","AssetTag":"rack nine left","Id":"System.Embedded.1","UserName":"mkessler","Password":null,"MinPasswordLength":8,"FirmwareVersion":"7.10.30.00","Placement":{"Rack":"R12","Row":"B"},"PostalAddress":{"City":"Busan","Country":"KR"},"PartLocation":{"ServiceLabel":"PCIe Slot 3"},"Contacts":[{"ContactName":"Jane Doe","PhoneNumber":"555 0100"}],"@odata.id":"/redfish/v1/Systems/J30A4C9K","Manufacturer":"Dell Inc.","Model":"PowerEdge R760","Latitude":37.5219}`,
			[]string{"node1", "J30A4C9K", "7XK2M93", "4c4c4544", "rack nine", "mkessler", "R12", "Busan", "Jane", "555 0100", "37.5219", `"KR"`}, []string{"0X1Y2Z", "System.Embedded.1", "7.10.30.00", "PCIe Slot 3", "PowerEdge R760", "Dell Inc.", `"Password":null`, `"MinPasswordLength":8`, "/redfish/v1/Systems/"}},
		{"where a chassis stands", JSON, `{"Location":{"PhysicalAddress":{"StreetAddress":"1001 SW 5th Avenue","PostalCode":"97204","StateOrProvince":"Oregon","City":"Portland"},"Placement":{"RackOffset":12,"RackOffsetUnits":"OpenU","Row":"North"}},"MACAddress":"23:11:8A:33:CF:EA","UUID":"GPU-8f1d2c3b-aaaa-bbbb-cccc-0123456789ab"}`,
			[]string{"5th Avenue", "97204", "Oregon", "Portland", "North", "33:CF:EA", "8f1d2c3b"}, []string{"OpenU", `"RackOffset":12`, "GPU-"}},
		{"what a system is called", JSON, `{"responses":[{"uri":"/redfish/v1/Systems/WebFrontEnd483","status":200,"body":{"Id":"WebFrontEnd483","Name":"WebFrontEnd483","Description":"the box of Umbrella"}},{"uri":"/redfish/v1/Systems?$expand=.","body":{"Members":[{"Id":"System.Embedded.1","Name":"Umbrella inference"},{"Name":"Computer System"}]}},{"uri":"/redfish/v1/Chassis/1/Sensors","body":{"Members":[{"Name":"Fan Bay 100"}]}}]}`,
			[]string{"FrontEnd483", "Umbrella"}, []string{"System.Embedded.1", "Computer System", "Fan Bay 100", "/redfish/v1/Systems/"}},
		{"a system numbered by its serial number", JSON, `{"responses":[{"uri":"/redfish/v1/Systems/437XR1138R2","body":{"Id":"437XR1138R2","SerialNumber":"437XR1138R2"}}]}`,
			[]string{"437XR1138R2", "name-1"}, nil},
		{"JSON that was cut off", JSON, `{"responses":[{"uri":"/redfish/v1/Systems/J30A4C9K","body":{"SerialNumber":"J30A4C9K","HostName":"hostx77","Sess`, []string{"J30A4C9K", "hostx77"}, []string{"Sess"}},
		{"JSON with escapes", JSON, `{"HostName":"\uc11c\uc6b8-gpu","Description":"for \u0067pu07","Path":"\/redfish\/v1\/x"}`, []string{`\uc11c`, "gpu07", `\u0067`}, []string{"Description"}},

		{"an SNMP table of addresses", SNMP, ".1.3.6.1.2.1.4.20.1.1.10.31.7.44 = IPAddress: 10.31.7.44\n.1.3.6.1.2.1.4.22.1.2.7.10.31.7.90 = OctetString: 0c 42 a1 b2 c3 d4\n.1.3.6.1.2.1.17.4.3.1.2.12.66.161.178.195.212 = Integer: 7\n.1.3.6.1.2.1.17.7.1.2.2.1.2.100.12.66.161.178.195.213 = Integer: 7\n.1.0.8802.1.1.2.1.4.2.1.4.0.7.1.1.4.10.31.7.91 = Integer: 1\n",
			[]string{"10.31.7.", "b2 c3 d4", "178.195.212", "178.195.213"}, []string{".1.3.6.1.2.1.4.20.1.1.", ".1.3.6.1.2.1.4.22.1.2.7.", "0c 42 a1", ".17.4.3.1.2.12.66.161.", ".2.1.2.100.12.66.161.", "Integer: 7"}},
		{"SNMP names", SNMP, ".1.3.6.1.2.1.1.1.0 = OctetString: \"APC Web/SNMP MN:AP8941 SN: 5A1234E56789\"\n.1.3.6.1.2.1.1.4.0 = OctetString: \"Jane Doe\"\n.1.3.6.1.2.1.1.5.0 = OctetString: \"pdu-b-left\"\n.1.3.6.1.2.1.1.6.0 = OctetString: \"Hall B\"\n.1.3.6.1.2.1.31.1.1.1.18.3 = OctetString: \"to customer Umbrella\"\n.1.3.6.1.2.1.31.1.1.1.1.3 = OctetString: \"Ethernet1/3\"\n.1.3.6.1.2.1.47.1.1.1.1.11.1 = OctetString: \"FOC2231X0AB\"\n.1.3.6.1.4.1.99.1 = OctetString: 67 70 75 30 37 00\n",
			[]string{"5A1234E56789", "Jane", "pdu-b", "Hall B", "Umbrella", "FOC2231X0AB", "67 70 75 30 37"}, []string{"MN:AP8941", "Ethernet1/3"}},

		{"secrets of numbers and ordinary words", Plain, "DB_PASS=monitor99\nPASS=server\nMYSQL_PWD=master\nrun --pin 48213377 --db-password storage\n-H 'X-Key: 5566778899'\nsecret=123456\npassword=server",
			[]string{"monitor99", "server", "master", "48213377", "storage", "5566778899", "123456"}, []string{"DB_PASS=[hidden]", "PASS=[hidden]", "run --pin [hidden]", "-H 'X-Key: [hidden]'"}},
		{"secrets with signs in them", Plain, "password=abc;def9\npassword: P@ss(word)tail\n//10.1.2.3/x /mnt cifs username=root,password=server,storage 0 0\n\"password\": \"kite\\\"tail7\"\npassword: correct horse battery staple\ntoken: ''Zq10x\nend",
			[]string{"abc", "def9", "P@ss", "tail", "server", "storage", "kite", "horse", "staple", "Zq10x"}, []string{"cifs username=root,password=[hidden] 0 0", "\nend"}},
		{"what stands behind a secret", Plain, "username=root,password=blue7,vers=3.0,rw 0 0\n{password=blue8, port=22}\nDB_PASS=blue9 /usr/bin/true\n(token=blue10) done",
			[]string{"blue"}, []string{"password=[hidden],vers=3.0,rw 0 0", "password=[hidden], port=22}", "DB_PASS=[hidden] /usr/bin/true", "(token=[hidden]) done"}},
		{"secrets in commands", Plain, "mysqldump -uroot -pBlue7Kite1 --all\ncurl -s -u api:11223344 -o x\nsshpass -p master ssh -p 2222\nsnmpwalk -v2c -c monitor99 -On\nipmitool -I lanplus -U root -P 'server 5' power status\nredis-cli -h localhost -a storage ping\ndocker login -u root -p falcon77",
			[]string{"Blue7", "11223344", "master", "monitor99", "server", "storage", "falcon77"}, []string{"-p[hidden] --all", ":[hidden] -o x", "sshpass -p [hidden] ssh -p 2222", "-v2c -c [hidden] -On", "-P '[hidden]' power status", "-a [hidden] ping"}},
		{"options that are no secret", Plain, "ssh -p 2222 -i x\nmkdir -p /data\ndocker run -p 8080:80 nginx\nmysql -p test\ncurl -u api\nnginx -c /etc/nginx/nginx.conf\nbypass: 1\nkey 1 of 2\npin 12 of connector\npassword changed by policy\nenable password",
			nil, []string{"ssh -p 2222 -i x", "mkdir -p /data", "-p 8080:80 nginx", "mysql -p test", "curl -u api", "-c /etc/nginx/nginx.conf", "bypass: 1", "key 1 of 2", "pin 12 of connector", "password changed by policy"}},
		{"secrets in lines of settings", Plain, "rocommunity monitor99 default\ncom2sec ro default server\ncreateUser root SHA \"storage1\" AES storage2\nrequirepass master\ntacacs-server key 7 0822455D0A16\nPresharedKey = 0123456789\nkey 5 12345678\nenable secret 5 $1$ab",
			[]string{"monitor99", "server\n", "storage", "master", "0822455D", "0123456789", "12345678", "$1$ab"}, []string{"rocommunity [hidden] default", "SHA \"[hidden]\" AES [hidden]", "tacacs-server key 7 [hidden]"}},
		{"more forms of a MAC address", Plain, "MAC 525400123456 link/ether aabbccddeeff\n0c42a1-b2c3d8 0c42-a1b2-c3da 0c_42_a1_b2_c3_dd\nMAC Address: 0c42:a1b2:c3d9",
			[]string{"123456", "ddeeff", "b2c3d8", "a1b2-c3da", "b2_c3_dd", "a1b2:c3d9"}, []string{"0c42a1-", "0c_42_a1_"}},
		{"numbers that are no address", Plain, "bytes 525400123456 0000:3b:00.0 1234-5678-9012 5001438012345679 00000000:18:00.0 2026-01-02",
			nil, []string{"525400123456", "0000:3b:00.0", "1234-5678-9012", "5001438012345679", "00000000:18:00.0", "2026-01-02"}},
		{"a WWN and a target", Plain, "WWPN: 5001438012345679\niqn.2004-10.example.contoso:falcon07 nqn.2014-08.example.contoso:nvme:falconvol",
			[]string{"12345679", "contoso", "falcon"}, []string{"iqn.2004-10.", "nqn.2014-08."}},
		{"serial numbers without a sign", Plain, "Serial Number   5CG1234XYZ\nSN 5CG1234XYA\nSN#5CG1234XYB\nSer. No.: 5CG1234XYC\nSerialNumber\t5CG1234XYD\nSerial console ttyS0 115200\nserial number not found",
			[]string{"5CG1234"}, []string{"Serial console ttyS0 115200", "serial number not found"}},
		{"keys that are cut", Plain, "-----BEGIN PRIVATE KEY-----\nMIIEabcd--efgh\nZmFrZWtleQ==\n-----END PRIVATE KEY-----\nafter\nZmFrZTIzNDU2\nZmFrZTU2Nw==\n-----END CERTIFICATE-----\nlast",
			[]string{"MIIE", "efgh", "ZmFrZ"}, []string{"after", "last"}},
		{"homes and telephones", Plain, "open /home/minsu/x and /Users/jihoon/y and C:\\Users\\sora\\z; call 01012345678 or 02)123-4567",
			[]string{"minsu", "jihoon", "sora", "12345678", "123-4567"}, []string{"/home/", "/Users/", "C:\\Users\\"}},
		{"what a BMC writes into its log", JSON, `{"Members":[{"Message":"Browser login: minsu - 10.31.7.44"},{"Message":"Login ID: jihoon from webguis"},{"Message":"User account sora2 was added by yuna."},{"Message":"Server name changed to falcon9."},{"Message":"Login attempt for dohyun failed"},{"Message":"The session by hana7 was opened"},{"Message":"//nas-hq/iso connected"}],"Description":"Uplink to Contoso cage 4","ServerFullyQualified":"kestrel9"}`,
			[]string{"minsu", "jihoon", "sora2", "yuna", "falcon9", "dohyun", "hana7", "nas-hq", "Contoso", "kestrel9"}, []string{"Browser login: ", " was added by ", "Server name changed to ", "Login attempt for ", " failed", "Uplink to ", " cage 4"}},
		{"what a BMC says of its parts", JSON, `[{"uri":"/redfish/v1/Chassis/1/PCIeDevices/1","body":{"Description":"Broadcom NetXtreme Gigabit Ethernet BCM5720"}},{"uri":"/redfish/v1/Systems/1/Bios","body":{"Description":"BIOS Configuration Pending Settings"}},{"uri":"/redfish/v1/Systems/1/LogServices/SEL/Entries/1","body":{"Message":"Power supply 2 failed: input voltage 198 V is below the lower critical threshold","MessageId":"PSU0003","SensorNumber":7}}]`,
			nil, []string{"Broadcom NetXtreme Gigabit Ethernet BCM5720", "BIOS Configuration Pending Settings", "Power supply 2 failed: input voltage 198 V is below the lower critical threshold", "PSU0003", `"SensorNumber":7`}},
		{"secrets in JSON", JSON, `{"RootPwd":"server","Communities":["storage","monitor99"],"AuthenticationKey":"12345678","PrivateKeyPem":"abc def","SnmpToken":44556677,"PasswordLength":8,"MaxPasswordAge":90,"Communities2":[{"CommunityString":"web"}]}`,
			[]string{"server", "storage", "monitor99", "12345678", "abc def", "44556677", `"web"`}, []string{`"RootPwd":"[hidden]"`, `"PasswordLength":8`, `"MaxPasswordAge":90`}},
		{"SNMP objects that nothing is known of", SNMP, ".1.3.6.1.4.1.99999.3.1.4 = OctetString: \"Contoso db\"\n.1.3.6.1.4.1.99999.3.1.5 = OctetString: \"minsu\"\n.1.3.6.1.4.1.99999.3.1.6 = OctetString: \"AB12CD34\"\n.1.3.6.1.4.1.99999.3.1.7 = OctetString: \"Jihoon Park 010 1234 5678\"\n.1.3.6.1.4.1.99999.3.1.8 = OctetString: \"billing-master\"\n",
			[]string{"Contoso", "minsu", "AB12CD34", "Jihoon", "1234 5678", "billing"}, []string{"-master\""}},
		{"what an SNMP device says of itself", SNMP, ".1.3.6.1.2.1.1.1.0 = OctetString: \"Schneider AP8853 rPDU2g\"\n.1.3.6.1.4.1.318.1 = OctetString: \"AP8853\"\n.1.3.6.1.4.1.318.2 = OctetString: \"v6.8.2\"\n.1.3.6.1.4.1.318.3 = OctetString: \"230 V 16 A 50 Hz 4.5 kWh\"\n.1.3.6.1.4.1.318.4 = OctetString: \"degC\"\n.1.3.6.1.4.1.318.5 = OctetString: \"Outlet Phase L1-L2 overload warning\"\n.1.3.6.1.4.1.318.6 = OctetString: \"sensor lost communication\"\n.1.3.6.1.4.1.318.7 = OctetString: \"Mar 15 2024 10:22:33\"\n.1.3.6.1.4.1.318.8 = OctetString: \"1.2.3 build 4567\"\n.1.3.6.1.4.1.318.9 = OctetString: \"AA12\"\n.1.3.6.1.4.1.318.10 = OctetString: \"GigabitEthernet1/0/1 SFP-10G-SR 1000BASE-T\"\n",
			nil, []string{"Schneider AP8853 rPDU2g", "\"AP8853\"", "\"v6.8.2\"", "230 V 16 A 50 Hz 4.5 kWh", "degC", "Outlet Phase L1-L2 overload warning", "sensor lost communication", "Mar 15 2024 10:22:33", "1.2.3 build 4567", "\"AA12\"", "GigabitEthernet1/0/1 SFP-10G-SR 1000BASE-T"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := one(c.form, c.text)
			for _, w := range c.gone {
				if strings.Contains(got.Text, w) {
					t.Errorf("%q is still there", w)
				}
			}
			for _, w := range c.stays {
				if !strings.Contains(got.Text, w) {
					t.Errorf("%q is gone", w)
				}
			}
			if t.Failed() {
				t.Logf("\n%s", got.Text)
			}
		})
	}
}

// What the probe prints is known by its sections: a cron table is written by people, a list of processors is not.
func TestSectionsOfTheProbe(t *testing.T) {
	for _, c := range []struct {
		section, text string
		gone, stays   []string
	}{
		{"hostname", "web", []string{"\nweb\n"}, nil},
		{"uname", "Linux\n6.8.0-60-generic\nx86_64\n#63-Ubuntu SMP PREEMPT_DYNAMIC Tue Apr 15 19:04:15 UTC 2025", nil, []string{"6.8.0-60-generic", "#63-Ubuntu"}},
		{"services", "chronyd.service   loaded active running NTP client/server\nacme-billing.service   loaded active running Acme Billing for Contoso\ngetty@tty1.service loaded active running Getty on tty1\nopenvpn-client@seoulhq.service loaded active running OpenVPN tunnel for seoulhq",
			[]string{"acme", "Acme", "Contoso", "seoulhq"}, []string{"chronyd.service   loaded active running NTP client/server", "getty@tty1.service", ".service", "openvpn-client@"}},
		{"ps-cpu", "    PID USER                             %CPU %MEM   RSS ELAPSED COMMAND\n   4242 mkessler                         98.1 12.0 104857600   86400 python3 /home/mkessler/zephyr/train.py --name moonshot --host 10.31.7.44\n   1 root                             0.0 0.0 1068       1 /usr/lib/systemd/systemd --system",
			[]string{"mkessler", "zephyr", "moonshot", "10.31.7.44"}, []string{"98.1 12.0 104857600", "python3", "/home/", "/usr/lib/systemd/systemd --system", "root  "}},
		{"cron", "==> /etc/crontab <==\n# back up the falcon cluster to nas3\n17 *\t* * *\troot\tcd / && run-parts --report /etc/cron.hourly\n0 3 * * * hyunwoo /opt/falcon/backup.sh nas3:/vol/falcon\nMAILTO=ops@acme.example\n==> /var/spool/cron/crontabs/mkessler <==\n@daily /usr/bin/true",
			[]string{"falcon", "nas3", "hyunwoo", "acme", "mkessler"}, []string{"==> /etc/crontab <==", "17 *\t* * *\troot\tcd / && run-parts --report /etc/cron.hourly", "0 3 * * * ", "MAILTO="}},
		{"config", "==> /etc/hosts <==\n127.0.0.1 localhost\n10.1.2.3 falcon-master falcon1 # the old one of kimchi\n\n==> /etc/fstab <==\nUUID=1b2c3d4e-0001-4000-8000-0a1b2c3d4e5f / ext4 defaults 0 1\nnas3:/export/falcon /mnt/falcon nfs4 rw,hard 0 0\n//filer.corp.lan/teams /srv cifs username=svcfiler,password=[hidden] 0 0\n\n==> /etc/resolv.conf <==\nnameserver 10.1.2.2\nsearch corp.lan\n\n==> /etc/ssh/sshd_config <==\nPermitRootLogin no\nAllowUsers mkessler deploy2",
			[]string{"falcon", "10.1.2.", "old one", "1b2c3d4e", "nas3", "filer", "teams", "corp.lan", "mkessler"}, []string{"127.0.0.1 localhost", " / ext4 defaults 0 1", "nfs4 rw,hard 0 0", "nameserver ", "PermitRootLogin no", "password=[hidden]"}},
		{"containers", "==> docker <==\nzephyr-web\tregistry.corp.lan:5000/zephyr/web:1.4\tUp 3 days\t0.0.0.0:80->80/tcp\nnginx\tnginx:1.27\tUp 2 hours\t", []string{"zephyr", "corp.lan"}, []string{"==> docker <==", ":1.4\tUp 3 days\t0.0.0.0:80->80/tcp", "nginx\tnginx:1.27\tUp 2 hours"}},
		{"lsblk-pairs", `NAME="sda" KNAME="sda" TYPE="disk" SIZE="960197124096" MODEL="SAMSUNG MZ7L3960" SERIAL="S6ESNS0W123456" WWN="0x5002538f12345678" LABEL="falcon-data" MOUNTPOINT="/srv/falcon" HCTL="0:0:0:0"`,
			[]string{"S6ESNS0W123456", "12345678", "falcon"}, []string{"SAMSUNG MZ7L3960", "960197124096", `HCTL="0:0:0:0"`}},
		{"df", "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/mapper/vg_falcon-lv_data ext4 100 50 50 50% /srv/falcon\nnas3:/export/home nfs4 100 50 50 50% /home", []string{"falcon", "nas3"}, []string{"/dev/mapper/vg_", "/srv/", "ext4 100 50 50 50%", "nfs4 100 50 50 50% /home"}},
		{"who", "kim      pts/0        Dec 20 17:11 (198.51.100.7)\nroot     tty1         Dec  1 08:05", []string{"kim", "198.51.100.7"}, []string{"pts/0        Dec 20 17:11 (", "root     tty1"}},
		{"sessions", "Id=3\nName=kim\nRemoteHost=bastion9\nService=sshd\nState=active", []string{"kim", "bastion9"}, []string{"Id=3", "Service=sshd", "State=active"}},
		{"kernel-errors", "2026-01-02T03:04:05+00:00 falcon9 kernel: nfs: server nas3 not responding, timed out\n2026-01-02T03:04:06+00:00 falcon9 kernel: Out of memory: Killed process 4242 (zephyrd) total-vm:1kB\n2026-01-02T03:04:07+00:00 falcon9 kernel: usb 1-1: SerialNumber: 4C530001",
			[]string{"falcon9", "nas3", "zephyrd", "4C530001"}, []string{"kernel: nfs: server ", " not responding, timed out", "Killed process 4242 ("}},
		{"ib-neighbors", "Node Description:...........MF0;ib-falcon1:MQM8700/U1\nGuid:............................0x0c42a10300b2c3d4", []string{"falcon", "00b2c3d4"}, []string{"MF0;", ":MQM8700/U1", "0x0c42a1"}},
		{"chrony", "Reference ID    : 0A010202 (ntp1.corp.lan)\nReference ID    : 0A010203 (10.1.2.3)\nStratum         : 3", []string{"0A010203", "ntp1", "corp.lan", "10.1.2.3"}, []string{"Stratum         : 3"}},
		{"nvidia", "index, name, uuid, serial, pci.bus_id\n0, NVIDIA H100 80GB HBM3, GPU-8f1d2c3b-aaaa-bbbb-cccc-0123456789ab, 1654922001234, 00000000:18:00.0", []string{"8f1d2c3b", "1654922001234"}, []string{"NVIDIA H100 80GB HBM3", "GPU-", "00000000:18:00.0"}},
		{"cmdline", "BOOT_IMAGE=/vmlinuz-6.8.0 root=/dev/mapper/vgfalcon-root ro ip=10.1.2.3::10.1.2.1:255.255.255.0:falcon9:eno1:none console=ttyS0,115200", []string{"falcon", "10.1.2."}, []string{"BOOT_IMAGE=/vmlinuz-6.8.0", "255.255.255.0", "console=ttyS0,115200"}},
	} {
		t.Run(c.section, func(t *testing.T) {
			got := probed(c.section, c.text)
			for _, w := range c.gone {
				if strings.Contains(got.Text, w) {
					t.Errorf("%q is still there", w)
				}
			}
			for _, w := range c.stays {
				if !strings.Contains(got.Text, w) {
					t.Errorf("%q is gone", w)
				}
			}
			if t.Failed() {
				t.Logf("\n%s", got.Text)
			}
		})
	}
}

// An answer is what a device sends, and one that is made to be slow is masked about as fast as another.
func TestSlowAnswers(t *testing.T) {
	const size = 256 << 10
	long := func(s string) string { return strings.Repeat(s, size/len(s)) }
	var nets strings.Builder
	for i := 0; nets.Len() < size; i++ {
		fmt.Fprintf(&nets, "172.%d.%d.%d ", 16+i>>16&15, i>>8&255, i&255)
		fmt.Fprintf(&nets, "%d.%d.%d.9 ", 11+i>>16, i>>8&255, i&255)
	}
	for name, text := range map[string]string{
		"links": long("://"), "links with hosts": long("a://b/"), "passwords": long("password:"), "passwords in lines": long("password: a "), "passwords with signs": long("password=a,"), "names in parts": long("dn:cn="), "serial numbers": long("sn:"),
		"hosts": long("host="), "networks": nets.String(), "keys": long("AAAA"), "ends of keys": long("-----END "), "beginnings of keys": long("-----BEGIN A-----"), "marks": long(`\"`), "commands": long("mysql -p "), "words": long("a."), "base64": long("YWJj/"), "strokes": long("//a"), "homes": long("/home/"),
		"numbers": long("12:"), "digits": long("1"), "minus": long("-"), "addresses": long("a@"), "brackets": long(`[`), "objects": long(`{"a":`),
	} {
		for _, form := range []Form{Plain, JSON, SNMP} {
			start := time.Now()
			one(form, text)
			// It takes some hundredths of a second. The square of the length took from eight seconds to minutes.
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("%s as %v took %v", name, form, took)
			}
		}
	}
}

// Nobody waits for an answer any more: the work ends, and there is no half of a file.
func TestMaskStops(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if r, err := Mask(ctx, []Piece{{Form: Plain, Text: "gpu07"}}, site); !errors.Is(err, context.Canceled) || r.Text != "" {
		t.Errorf("got %q and %v", r.Text, err)
	}
	ctx, stop = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	start := time.Now()
	_, err := Mask(ctx, []Piece{{Form: Plain, Text: strings.Repeat("falcon9.corp.lan 10.31.7.44 password=blue7 0c:42:a1:b2:c3:d4\n", 400_000)}}, site)
	if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took > 3*time.Second {
		t.Errorf("got %v after %v", err, took)
	}
}

// The same thing is called the same all through, and two things are never called the same.
func TestTheSameStaysTheSame(t *testing.T) {
	got := one(Plain, "10.31.7.44 10.31.7.45 10.31.8.1 10.31.7.44 10.31.7.0/24 10.31.7.255\n0c:42:a1:b2:c3:d4 0c42.a1b2.c3d4 0c:42:a1:b2:c3:d5\nserial: J30A4C9K serial: J30A4C9L J30A4C9K")
	lines := strings.Split(got.Text, "\n")
	a := strings.Fields(lines[0])
	net := a[0][:strings.LastIndex(a[0], ".")+1]
	if a[0] != a[3] || a[0] == a[1] || !strings.HasPrefix(a[1], net) || strings.HasPrefix(a[2], net) || a[4] != net+"0/24" || a[5] != net+"255" {
		t.Errorf("addresses %v", a)
	}
	mac := strings.Fields(lines[1])
	if strings.ReplaceAll(mac[0], ":", "") != strings.ReplaceAll(mac[1], ".", "") || mac[0] == mac[2] {
		t.Errorf("MACs %v", mac)
	}
	s := regexp.MustCompile(`[A-Z]\d{2}[A-Z]\d[A-Z]\d[A-Z]`).FindAllString(lines[2], -1)
	if len(s) != 3 || s[0] != s[2] || s[0] == s[1] {
		t.Errorf("serials %v", lines[2])
	}
}

// Two runs over the same answer give the same file: the one that was looked at is the one that is sent.
func TestTheSameFileTwice(t *testing.T) {
	text := "gpu07 node1 10.31.7.44 0c:42:a1:b2:c3:d4 hq-gpu-08 SGH724XKQP 7XK2M93 fd00::1 fd00::2 sw-core-a jane@acme.example mkessler@bastion"
	first := one(Plain, text).Text
	for i := 0; i < 20; i++ {
		if again := one(Plain, text).Text; again != first {
			t.Fatalf("%s\n%s", first, again)
		}
	}
}

// What stands under each other in a table still does.
func TestColumnsStayInLine(t *testing.T) {
	got := probed("ports", "tcp LISTEN 0      128   10.31.7.44:22         0.0.0.0:* x\ntcp LISTEN 0      128      0.0.0.0:22         0.0.0.0:* x\ntcp LISTEN 0      128   172.16.254.254:22     0.0.0.0:* x").Text
	var at []int
	for _, l := range strings.Split(got, "\n") {
		if strings.HasPrefix(l, "tcp") {
			at = append(at, strings.Index(l, ":* x"))
		}
	}
	if len(at) != 3 || at[0] != at[1] || at[1] != at[2] {
		t.Errorf("columns at %v\n%s", at, got)
	}
}

// A rack called as the revision of a BIOS is takes nothing out of the text, and one with a name of its own does.
func TestShortCodesStay(t *testing.T) {
	o := Options{Known: []Known{{Name, "rack", "A01"}, {Name, "rack", "GPU row Kestrel"}, {Name, "host", "db1"}}}
	got := masked([]Piece{{Form: Plain, Text: "BIOS Revision: A01, slot A01, beside GPU row Kestrel, from db1"}}, o)
	if want := "BIOS Revision: A01, slot A01, beside rack-1, from host-1"; got.Text != want {
		t.Errorf("%q, want %q", got.Text, want)
	}
}

// A person, a customer or a cluster with as short a name is somebody's, and goes.
func TestShortNamesGo(t *testing.T) {
	o := Options{Known: []Known{{Name, "user", "jk12"}, {Name, "name", "lg2"}, {Name, "room", "HQ3"}, {Name, "site", "DC7"}}}
	got := masked([]Piece{{Form: Plain, Text: "jk12 is on lg2 in HQ3 of DC7"}}, o)
	for _, w := range []string{"jk12", "lg2", "HQ3", "DC7"} {
		if strings.Contains(got.Text, w) {
			t.Errorf("%q is still there: %s", w, got.Text)
		}
	}
}

// The words that a person adds go wherever they stand, also in dcimsum's own lines.
func TestWordsToHide(t *testing.T) {
	o := site
	o.Hide = []string{"Umbrella", "q7", "eth0"}
	got := masked([]Piece{{Form: Fixed, Text: "device umbrella-1\n"}, {Form: Plain, Text: "UMBRELLA corp.umbrella q7x eth0 eth1\n"}}, o)
	for _, w := range []string{"mbrella", "MBRELLA", "q7", "eth0"} {
		if strings.Contains(got.Text, w) {
			t.Errorf("%q is still there: %s", w, got.Text)
		}
	}
	if !strings.Contains(got.Text, "eth1") {
		t.Errorf("eth1 is gone: %s", got.Text)
	}
	for _, c := range got.Counts {
		if c.Kind == Word && (c.Values != 3 || c.Places != 5) {
			t.Errorf("counted %+v", c)
		}
	}
}

// The places that are told are those where the text is another.
func TestChanges(t *testing.T) {
	got := masked([]Piece{{Form: Fixed, Text: "head 10.0.0.1\n"}, {Form: Plain, Text: "서울 10.31.7.44 ok\n\nmail kim@acme.example"}}, site)
	lines := strings.Split(got.Text, "\n")
	if lines[0] != "head 10.0.0.1" {
		t.Errorf("dcimsum's own line became %q", lines[0])
	}
	var seen []string
	for _, c := range got.Changes {
		seen = append(seen, string(c.Kind)+" "+string([]rune(lines[c.Line-1])[c.From:c.To]))
	}
	if len(seen) != 3 || !strings.HasPrefix(seen[0], "name name-") || !strings.HasPrefix(seen[1], "address 1") || !strings.HasPrefix(seen[2], "contact ") {
		t.Errorf("changes %q in %q", seen, got.Text)
	}
}

// A long answer must not make the person wait, nor must an installation with many things.
func BenchmarkMask(b *testing.B) {
	was := site
	defer func() { site = was }()
	for i := 0; i < 20000; i++ {
		n := strconv.Itoa(i)
		site.Known = append(site.Known, Known{Name, "host", "hall-b-r" + n + "-u12"}, Known{Serial, "", "SGH7" + n + "XK"}, Known{Address, "", "10." + strconv.Itoa(i>>8) + "." + strconv.Itoa(i&255) + ".7"})
	}

	line := "2026-01-02T03:04:05+00:00 falcon9 kernel: eth0 0c:42:a1:b2:c3:d4 10.31.7.44 SerialNumber: J30A4C9K and some more words of a line\n"
	text := strings.Repeat(line, 8<<20/len(line))
	b.SetBytes(int64(len(text)))
	for i := 0; i < b.N; i++ {
		one(Plain, text)
	}
}
