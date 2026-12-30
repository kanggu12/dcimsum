package alerts

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// The words of the messages. They are the pages' own (web/src/i18n/areas), which a test holds
// them against: a fault has one name, in a message and on the page the message links to.

// faultNames are the kinds of fault, by language.
var faultNames = map[string]map[string]string{
	"en": {
		"ssh": "SSH collection failed", "bmc": "BMC collection failed", "snmp": "No SNMP response", "power_off": "Powered off", "drive": "Disk fault",
		"array": "RAID degraded", "raid_controller": "RAID controller fault", "psu": "Power supply fault", "gpu_lost": "GPU not detected", "gpu_ecc": "GPU ECC errors",
		"bmc.other_machine": "BMC of another machine", "gpu_fault": "GPU fault", "dimm": "Memory module fault", "bmc.log": "Hardware error in the BMC log", "kernel.hardware": "Hardware error in the kernel log", "tool.stuck": "Command does not answer", "pci_link": "PCIe lanes reduced",
		"gpu_link": "GPU PCIe lanes reduced", "sensor": "Sensor over threshold", "bmc_health": "BMC reports a fault",
		"inlet": "High inlet temperature", "gpu_temp": "High GPU temperature", "filesystem.hung": "File server does not answer", "filesystem": "Low disk space", "filesystem.filling": "Disk filling up", "memory": "Low memory",
		"link": "Port link down", "ib_port": "InfiniBand port inactive", "service": "Service failed", "certificate": "Certificate expiry", "clock": "Clock drift",
		"cluster_node": "Cluster node fault", "cluster_alert": "Prometheus alert",
		// A fault of a rack, not of a device: it was not checked at the rack in time.
		"check.overdue":          "Rack check due",
		"space.reservation_over": "Reservation past its day",
		"life.warranty_ending":   "Warranty ending", "life.end_of_support": "Model out of support", "life.rma_return": "RMA return due", "life.firmware": "Firmware off its baseline",
		"power.single_source": "Power not redundant", "power.failover_over": "Over rating if a feed fails",
		"leak.detected": "Leak detected", "power.on_battery": "UPS on battery", "power.battery_low": "UPS battery low", "cooling.alarm": "Cooling unit alarm",
		"power.over":     "Over power rating",
		"snmp.bank_over": "High PDU breaker load", "snmp.smoke": "Smoke detected", "snmp.battery_replace": "UPS battery to be replaced", "snmp.self_test": "UPS self-test failed",
		"power.ups_load":      "High UPS load",
		"rack.power_over":     "Rack over power budget",
		"rack.weight_over":    "Rack over weight limit",
		"spare.low":           "Spare part low",
		"cluster.unreachable": "Cluster not readable",
		"netbox.failed":       "NetBox sync failed",
		"secret_store.error":  "Secret store not readable",
		"gateway.offline":     "Gateway not connected",
		"gateway.elsewhere":   "Gateway connected from a new address",
		"backup.failed":       "Automatic backup failed",
		"server.disk":         "Data folder running out of space",
		"server.lost":         "dcimsum server gone",
		"alert.failed":        "Alert channel failing",
		"secret.old":          "Credential not changed for long",
	},
	"ko": {
		"ssh": "SSH 수집 실패", "bmc": "BMC 수집 실패", "snmp": "SNMP 응답 없음", "power_off": "전원 꺼짐", "drive": "디스크 이상",
		"array": "RAID 이상", "raid_controller": "RAID 컨트롤러 이상", "psu": "전원 장치 이상", "gpu_lost": "GPU 인식 안 됨", "gpu_ecc": "GPU ECC 오류",
		"bmc.other_machine": "다른 장비의 BMC", "gpu_fault": "GPU 이상", "dimm": "메모리 모듈 이상", "bmc.log": "BMC 로그에 하드웨어 오류", "kernel.hardware": "커널 로그에 하드웨어 오류", "tool.stuck": "명령 응답 없음", "pci_link": "PCIe 레인 감소",
		"gpu_link": "GPU PCIe 레인 감소", "sensor": "센서 임계값 초과", "bmc_health": "BMC 상태 이상",
		"inlet": "흡기 온도 높음", "gpu_temp": "GPU 온도 높음", "filesystem.hung": "파일 서버 응답 없음", "filesystem": "디스크 공간 부족", "filesystem.filling": "디스크 곧 가득 참", "memory": "메모리 부족",
		"link": "포트 연결 끊김", "ib_port": "InfiniBand 포트 비활성", "service": "서비스 실패", "certificate": "인증서 만료", "clock": "시각 오차",
		"cluster_node": "클러스터 노드 이상", "cluster_alert": "Prometheus 알림",
		"check.overdue":          "랙 현장 점검 기한 지남",
		"space.reservation_over": "유닛 예약 기한 지남",
		"life.warranty_ending":   "보증 만료 임박", "life.end_of_support": "모델 지원 종료", "life.rma_return": "RMA 반송 기한", "life.firmware": "기준과 다른 펌웨어",
		"power.single_source": "전원 이중화 안 됨", "power.failover_over": "한쪽 전원 장애 시 정격 초과",
		"leak.detected": "누수 감지", "power.on_battery": "UPS 배터리 운전", "power.battery_low": "UPS 배터리 부족", "cooling.alarm": "냉방기 알람",
		"power.over":     "정격 전력 초과",
		"snmp.bank_over": "PDU 차단기 부하율 높음", "snmp.smoke": "연기 감지", "snmp.battery_replace": "UPS 배터리 교체 필요", "snmp.self_test": "UPS 자가 진단 실패",
		"power.ups_load":      "UPS 부하율 높음",
		"rack.power_over":     "랙 전력 예산 초과",
		"rack.weight_over":    "랙 하중 초과",
		"spare.low":           "예비 부품 부족",
		"cluster.unreachable": "클러스터 연결 안 됨",
		"netbox.failed":       "NetBox 연동 실패",
		"secret_store.error":  "비밀 저장소 읽기 실패",
		"gateway.offline":     "게이트웨이 연결 안 됨",
		"gateway.elsewhere":   "게이트웨이가 새 주소에서 연결됨",
		"backup.failed":       "자동 백업 실패",
		"server.disk":         "데이터 폴더 공간 부족",
		"server.lost":         "dcimsum 서버 사라짐",
		"alert.failed":        "알림 채널 전송 실패",
		"secret.old":          "오래 바꾸지 않은 자격증명",
	},
}

// kindNames are the kinds of what a log tells, for an entry that names no part.
var kindNames = map[string]map[string]string{
	"en": {"memory": "Memory", "cpu": "Processor", "pcie": "PCIe", "gpu": "GPU", "storage": "Disk", "power": "Power supply", "temperature": "Temperature", "fan": "Fan", "voltage": "Voltage", "network": "Network", "system": "Operating system", "on": "Turned on", "off": "Turned off", "boot": "Started", "access": "Access", "other": "Other"},
	"ko": {"memory": "메모리", "cpu": "CPU", "pcie": "PCIe", "gpu": "GPU", "storage": "디스크", "power": "전원 장치", "temperature": "온도", "fan": "팬", "voltage": "전압", "network": "네트워크", "system": "운영체제", "on": "켜짐", "off": "꺼짐", "boot": "부팅", "access": "접속", "other": "기타"},
}

// subjectOf is the part a fault is of, in words where it is no name of the machine's own.
func subjectOf(lang, code, subject string) string {
	if v, ok := kindNames[lang][subject]; ok && (code == health.BMCLog || code == health.KernelLog) {
		return v
	}
	return subject
}

// detailWords are what some kinds say besides a value, by the detail the fault was stored with.
// {n} is its number and {value} the number in its unit.
var detailWords = map[string]map[string]string{
	"en": {
		"drive.smart": "SMART self-check failed", "drive.pending": "{n} unreadable sectors", "drive.pending_one": "1 unreadable sector",
		"drive.wear": "{value} of lifetime used", "array.degraded": "disk missing", "array.inactive": "inactive", "array.failed": "failed",
		"drive.failed": "failed", "drive.offline": "taken offline", "drive.predicted": "failure predicted",
		"raid_controller.battery_failed": "battery failed", "raid_controller.battery_degraded": "battery degraded", "raid_controller.health": "reported by the controller",
		"array.rebuilding": "rebuilding, {value}", "gpu_lost.n": "{n} missing from the driver",
		"gpu_lost.n_one": "1 missing from the driver", "gpu_ecc.n": "{n} errors", "gpu_ecc.n_one": "1 error",
		"bmc.other_machine.own": "the machine itself says {own}", "log.n": "{n} entries", "log.n_one": "1 entry", "tool.stuck.nvidia-smi": "the GPU driver hangs", "tool.stuck.df": "a file system hangs", "tool.stuck.smartctl": "a disk hangs", "tool.stuck.lsblk": "a disk hangs", "pci_link.width": "{now} of {full} lanes",
		"gpu_link.width": "{now} of {full} lanes", "clock.off": "off by {value}", "clock.unsynced": "not synchronized",
		"certificate.expired": "expired", "certificate.soon": "{n} days left", "certificate.soon_one": "1 day left",
		"space.reservation_over.n": "until {day}, {n} days ago", "space.reservation_over.n_one": "until {day}, 1 day ago",
		"check.overdue.never": "never checked", "check.overdue.days": "last checked {n} days ago", "check.overdue.days_one": "last checked 1 day ago",
		"life.warranty_ending.soon": "ends {day}, {n} days left", "life.warranty_ending.soon_one": "ends {day}, 1 day left", "life.warranty_ending.today": "ends today",
		"life.rma_return.soon": "by {day}, {n} days left", "life.rma_return.soon_one": "by {day}, 1 day left", "life.rma_return.today": "by today", "life.rma_return.late": "since {day}, {n} days late", "life.rma_return.late_one": "since {day}, 1 day late",
		"life.end_of_support.ended": "since {day}", "life.firmware.exact": "{have}, baseline {want}", "life.firmware.least": "{have}, baseline {want} or later",
		"power.single_source.n": "all {n} power cables through it", "power.failover_over.if": "{value} when {part} fails",
		"power.single_source.out": "{part} gives no power, the other {n} cables all through it", "power.single_source.out_one": "{part} gives no power, the other cable through it",
		"power.on_battery.left": "{value} left", "power.battery_low.charge": "{value} charged", "power.battery_low.depleted": "depleted",
		"limit":                "{value} (limit {limit})",
		"spare.low.n":          "{n} left, minimum {limit}",
		"secret.old.n":         "changed {n} days ago",
		"filesystem.filling.n": "full in about {n} days", "filesystem.filling.n_one": "full in about 1 day", "filesystem.filling.today": "full within a day",
		"server.disk.backup":    "no room for the next backup",
		"system.unreachable":    "connection failed",
		"system.timeout":        "timed out",
		"system.auth":           "sign-in refused",
		"system.permission":     "no permission",
		"system.certificate":    "certificate not trusted",
		"system.protocol":       "invalid response",
		"system.not_configured": "not configured",
		"system.unsupported":    "version not supported",
		"system.internal":       "internal error",
		"system.stopped":        "stopped",
		"system.refused":        "nothing stored",
		"system.failed":         "failed",
		"system.address":        "address cannot be used",
		"system.tls":            "TLS connection failed",
		"system.no_tls":         "no TLS on the mail server",
		"system.redirect":       "redirected to another address",
		"system.status":         "rejected by the server",
		"system.recipient":      "recipient refused",
		"system.secret":         "stored secret not readable",
		// Of a store that answers: what is wrong is in it.
		"secret_store.error.not_configured": "path or field missing",
		"secret_store.error.permission":     "no permission to read a path",
		"system.secret_store":               "secret store not readable",
		// How the last connection of a gateway ended.
		"gateway.offline.never":  "never connected",
		"gateway.offline.closed": "program stopped",
		"gateway.offline.silent": "no response",
		"gateway.offline.broken": "connection lost",
		"gateway.offline.server": "not back since the server restarted",
		"gateway.offline.token":  "token replaced",
	},
	"ko": {
		"drive.smart": "SMART 자체 검사 실패", "drive.pending": "읽을 수 없는 섹터 {n}개", "drive.wear": "수명 사용률 {value}",
		"array.degraded": "디스크 누락", "array.inactive": "비활성", "array.failed": "실패",
		"drive.failed": "실패", "drive.offline": "분리됨", "drive.predicted": "장애 예측됨",
		"raid_controller.battery_failed": "배터리 이상", "raid_controller.battery_degraded": "배터리 성능 저하", "raid_controller.health": "컨트롤러 자체 진단",
		"array.rebuilding": "재구성 중 {value}",
		"gpu_lost.n":       "드라이버에서 {n}장 누락", "gpu_ecc.n": "오류 {n}건", "bmc.other_machine.own": "장비 자신의 시리얼은 {own}", "log.n": "{n}건", "tool.stuck.nvidia-smi": "GPU 드라이버가 멈춤", "tool.stuck.df": "파일 시스템이 멈춤", "tool.stuck.smartctl": "디스크가 멈춤", "tool.stuck.lsblk": "디스크가 멈춤", "pci_link.width": "{full}레인 중 {now}레인",
		"gpu_link.width": "{full}레인 중 {now}레인",
		"clock.off":      "{value} 오차", "clock.unsynced": "동기화 안 됨", "certificate.expired": "만료됨", "certificate.soon": "{n}일 남음",
		"space.reservation_over.n": "{day}까지, {n}일 지남",
		"check.overdue.never":      "점검 기록 없음", "check.overdue.days": "마지막 점검 {n}일 전",
		"life.warranty_ending.soon": "{day} 만료, {n}일 남음", "life.warranty_ending.today": "오늘 만료", "life.rma_return.soon": "{day}까지, {n}일 남음", "life.rma_return.today": "오늘까지", "life.rma_return.late": "{day}까지, {n}일 지남", "life.end_of_support.ended": "{day}부터",
		"life.firmware.exact": "{have}, 기준 {want}", "life.firmware.least": "{have}, 기준 {want} 이상",
		"power.single_source.n": "전원 케이블 {n}개 모두 이곳을 거침", "power.failover_over.if": "{part} 장애 시 {value}",
		"power.single_source.out": "{part} 이상, 남은 전원 케이블 {n}개가 이곳을 거침",
		"power.on_battery.left":   "{value} 남음", "power.battery_low.charge": "충전량 {value}", "power.battery_low.depleted": "방전됨",
		"limit":                             "{value} (한도 {limit})",
		"spare.low.n":                       "{n}개 남음, 최소 {limit}개",
		"secret.old.n":                      "{n}일 전 변경",
		"filesystem.filling.n":              "약 {n}일 뒤 가득 참",
		"filesystem.filling.today":          "하루 안에 가득 참",
		"server.disk.backup":                "다음 백업을 저장할 공간 없음",
		"system.unreachable":                "연결 실패",
		"system.timeout":                    "응답 시간 초과",
		"system.auth":                       "인증 거부",
		"system.permission":                 "권한 없음",
		"system.certificate":                "인증서 신뢰 안 됨",
		"system.protocol":                   "올바르지 않은 응답",
		"system.not_configured":             "설정 누락",
		"system.unsupported":                "지원하지 않는 버전",
		"system.internal":                   "내부 오류",
		"system.stopped":                    "중지됨",
		"system.refused":                    "저장된 내용 없음",
		"system.failed":                     "실패",
		"system.address":                    "사용할 수 없는 주소",
		"system.tls":                        "TLS 연결 실패",
		"system.no_tls":                     "메일 서버가 TLS를 지원하지 않음",
		"system.redirect":                   "다른 주소로 리디렉션됨",
		"system.status":                     "서버가 요청을 거부함",
		"system.recipient":                  "받는 주소 거부",
		"system.secret":                     "저장된 비밀을 읽을 수 없음",
		"secret_store.error.not_configured": "경로나 필드 없음",
		"secret_store.error.permission":     "경로 읽기 권한 없음",
		"system.secret_store":               "비밀 저장소 읽기 실패",
		"gateway.offline.never":             "연결된 적 없음",
		"gateway.offline.closed":            "프로그램 종료됨",
		"gateway.offline.silent":            "응답 없음",
		"gateway.offline.broken":            "연결 끊김",
		"gateway.offline.server":            "서버 재시작 후 연결 안 됨",
		"gateway.offline.token":             "토큰 교체됨",
	},
}

// collectWords are why a device could not be read, the detail of the kinds ssh, bmc and snmp.
var collectWords = map[string]map[string]string{
	"en": {
		"unreachable": "Connection failed", "auth": "Sign-in refused", "host_key_changed": "SSH host key changed",
		"tls_pin_changed": "BMC certificate changed", "timeout": "Timed out", "busy": "Jump host connection limit reached",
		"protocol": "Invalid response", "permission": "sudo refused", "not_configured": "Not configured",
		"reach_unconfirmed": "Connection not confirmed", "unsupported": "Not supported", "internal": "Internal error",
		"interrupted": "Cut off: server stopped", "udp_through_jump_host": "Not possible through a jump host",
		"gateway_offline": "Gateway not connected", "gateway_refused": "Address not allowed by the gateway",
		"gateway_itself": "Machine that the gateway runs on",
	},
	"ko": {
		"unreachable": "연결 실패", "auth": "로그인 거부", "host_key_changed": "SSH 호스트 키 변경됨",
		"tls_pin_changed": "BMC 인증서 변경됨", "timeout": "시간 초과", "busy": "경유 호스트 연결 한도 초과",
		"protocol": "올바르지 않은 응답", "permission": "sudo 권한 거부", "not_configured": "설정 누락",
		"reach_unconfirmed": "연결 확인 대기", "unsupported": "지원 안 함", "internal": "dcimsum 내부 오류",
		"interrupted": "서버 종료로 중단됨", "udp_through_jump_host": "경유 호스트 사용 불가",
		"gateway_offline": "게이트웨이 연결 안 됨", "gateway_refused": "게이트웨이가 허용하지 않는 주소",
		"gateway_itself": "게이트웨이가 실행되는 서버의 주소",
	},
}

// levelNames are the levels, as the lists show them.
var levelNames = map[string]map[string]string{
	"en": {"warning": "Warning", "critical": "Critical"},
	"ko": {"warning": "주의", "critical": "심각"},
}

// phrases are the rest of a message.
var phrases = map[string]map[string]string{
	"en": {
		"opened": "{n} new issues", "opened_one": "1 new issue", "ended": "{n} issues resolved", "ended_one": "1 issue resolved",
		"over": "Resolved", "devices": "{n} devices", "devices_one": "1 device", "racks": "{n} racks", "racks_one": "1 rack",
		"rooms": "{n} rooms", "more": "and {n} more", "since": "since {at}", "lasted": "{from} to {to}",
		"open": "Open dcimsum", "rest": "{n} more issues are in dcimsum.", "rest_one": "1 more issue is in dcimsum.",
		"test": "Test alert", "test.body": "Alerts from {name} will arrive here, and look like this:",
		"critical": "{n} critical", "again": "Still there", "again_n": "{n} issues still there", "again_n_one": "1 issue still there",
		"acked": "Acknowledged", "acked.by": "Acknowledged by {who}", "acked_n": "{n} issues acknowledged", "acked_n_one": "1 issue acknowledged", "ack": "Acknowledge",
		"silent": "No response ({ways})", "unread": "Collection failed ({ways})", "passed": "nobody acknowledged it in {name}",
		"alive": "dcimsum is working", "alive.body": "Open issues: {critical} critical, {warning} warnings.",
		// Of a ticket: what became of the issues it is about.
		"removed": "Deleted in dcimsum", "removed_n": "{n} issues ended by a deletion", "removed_n_one": "1 issue ended by a deletion",
		"worse.critical": "Now critical", "worse.warning": "Now a warning", "back.critical": "Back, critical", "back.warning": "Back, warning",
		"ticket.left": "{n} of its {all} issues are still there.", "ticket.left_one": "1 of its {all} issues is still there.", "ticket.over": "All its {all} issues are resolved.", "ticket.none": "None of its {all} issues is left.",
		"ticket.from": "Opened by dcimsum ({name}).", "ticket.from.here": "Opened by dcimsum.", "ticket.test": "Test ticket", "ticket.test.body": "Tickets from {name} are opened here and look like this. This one can be closed.",
		"ticket.step.move": "Move", "ticket.step.install": "Install", "ticket.step.remove": "Remove", "ticket.step.connect": "Connect", "ticket.step.disconnect": "Disconnect", "ticket.work.when": "When: {when}", "ticket.work.who": "Assignee: {who}", "ticket.work.open": "Open the work order",
	},
	"ko": {
		"opened": "새 이슈 {n}건", "ended": "해결된 이슈 {n}건", "over": "해결됨", "devices": "장비 {n}대", "racks": "랙 {n}개",
		"rooms": "서버룸 {n}곳", "more": "외 {n}대", "since": "{at}부터", "lasted": "{from}부터 {to}까지", "open": "dcimsum 열기",
		"rest": "나머지 {n}건은 dcimsum에서 확인하세요.", "test": "테스트 알림", "test.body": "{name}의 알림이 이 채널로 다음과 같이 전송됩니다.",
		"critical": "심각 {n}건", "again": "아직 해결 안 됨", "again_n": "아직 해결 안 된 이슈 {n}건",
		"acked": "확인됨", "acked.by": "{who} 확인", "acked_n": "확인된 이슈 {n}건", "ack": "확인",
		"silent": "응답 없음({ways})", "unread": "수집 실패({ways})", "passed": "{name} 채널에서 확인한 사람 없음",
		"alive": "dcimsum 작동 중", "alive.body": "열린 이슈: 심각 {critical}건, 주의 {warning}건.",
		"removed": "dcimsum에서 삭제됨", "removed_n": "삭제로 끝난 이슈 {n}건",
		"worse.critical": "심각으로 악화", "worse.warning": "주의로 변경", "back.critical": "다시 발생, 심각", "back.warning": "다시 발생, 주의",
		"ticket.left": "이 티켓의 이슈 {all}건 중 {n}건이 남아 있습니다.", "ticket.over": "이 티켓의 이슈 {all}건이 모두 해결됐습니다.", "ticket.none": "이 티켓의 이슈 {all}건이 모두 없어졌습니다.",
		"ticket.from": "dcimsum({name})에서 만든 티켓입니다.", "ticket.from.here": "dcimsum에서 만든 티켓입니다.", "ticket.test": "테스트 티켓", "ticket.test.body": "{name}의 티켓은 다음과 같이 만들어집니다. 이 티켓은 닫아도 됩니다.",
		"ticket.step.move": "이동", "ticket.step.install": "설치", "ticket.step.remove": "철거", "ticket.step.connect": "연결", "ticket.step.disconnect": "분리", "ticket.work.when": "일정: {when}", "ticket.work.who": "담당자: {who}", "ticket.work.open": "작업 열기",
	},
}

// fill puts values into a text: fill(s, "n", 3) for {n}.
func fill(text string, pairs ...any) string {
	for i := 0; i+1 < len(pairs); i += 2 {
		text = strings.ReplaceAll(text, "{"+pairs[i].(string)+"}", fmt.Sprint(pairs[i+1]))
	}
	return text
}

// pick is one text of a table. One thing has a text of its own in English; without one, the text
// for several.
func pick(table map[string]map[string]string, lang, key string, n int64) string {
	words := table[lang]
	if n == 1 {
		if one, ok := words[key+"_one"]; ok {
			return one
		}
	}
	return words[key]
}

func say(lang, key string, pairs ...any) string { return fill(phrases[lang][key], pairs...) }

// count is say for a number of things.
func count(lang, key string, n int64) string {
	return fill(pick(phrases, lang, key, n), "n", number(float64(n), 0))
}

// faultName is a kind of fault in words; one that has none (from a newer version of the
// database) is its code, readable at least.
func faultName(lang, code string) string {
	if v, ok := faultNames[lang][code]; ok {
		return v
	}
	return strings.ReplaceAll(code, "_", " ")
}

// systemKinds are the kinds of fault of another system, whose detail is the class of what failed.
var systemKinds = []string{health.ClusterUnreachable, health.NetBoxFailed, health.SecretStoreError, health.AlertFailed, health.GatewayOffline}

// faultDetail is how bad a fault is, in words: the page's faultDetail.
func faultDetail(lang string, i *model.Issue) string {
	value, limit, n := "", "", 0.0
	if i.Value != nil {
		n = *i.Value
		value = withUnit(lang, n, i.Unit)
	}
	if i.Limit != nil {
		limit = withUnit(lang, *i.Limit, i.Unit)
	}
	of := func(key string, pairs ...any) string {
		return fill(pick(detailWords, lang, key, int64(n)), append(pairs, "n", number(n, 2), "value", value, "limit", limit)...)
	}
	known := func(key string) string {
		if v := of(key); v != "" {
			return v
		}
		return i.Detail
	}
	switch i.Code {
	case "ssh", "bmc", "snmp":
		if v, ok := collectWords[lang][i.Detail]; ok {
			return v
		}
		return i.Detail
	case "drive", "array", "raid_controller", "certificate":
		return known(i.Code + "." + i.Detail)
	case "gpu_lost":
		// With the slots of those that are gone, when they are known.
		if i.Detail != "" {
			return of("gpu_lost.n") + ", PCI " + i.Detail
		}
		return of("gpu_lost.n")
	case "gpu_ecc":
		return of("gpu_ecc.n")
	case "gpu_link", health.PCILink:
		return of(i.Code+".width", "now", "x"+number(n, 0), "full", i.Detail)
	case health.BMCLog, health.KernelLog:
		// How often, and what the BMC wrote the last time.
		if i.Detail == "" {
			return of("log.n")
		}
		return i.Detail + " (" + of("log.n") + ")"
	case health.OtherMachine:
		return of("bmc.other_machine.own", "own", i.Detail)
	case health.ToolStuck:
		return of("tool.stuck." + i.Subject)
	case "clock":
		if i.Value == nil {
			return of("clock.unsynced")
		}
		return of("clock.off")
	case "ib_port", "service":
		return i.Detail
	case model.CheckOverdue:
		// The days since the rack's last check, or that it never had one.
		if i.Detail == "never" {
			return of("check.overdue.never")
		}
		return of("check.overdue.days")
	case model.ReservationOver:
		// The value is the days since its last day, which is the detail.
		return of("space.reservation_over.n", "day", i.Detail)
	case "life.warranty_ending":
		// The value is the days left, and the detail the warranty's last day.
		if n == 0 {
			return of("life.warranty_ending.today")
		}
		return of("life.warranty_ending.soon", "day", i.Detail)
	case health.ReturnDue:
		// The value is the days left, negative once the day has passed, and the detail that day.
		switch {
		case n == 0:
			return of("life.rma_return.today")
		case n < 0:
			n = -n
			return of("life.rma_return.late", "day", i.Detail)
		}
		return of("life.rma_return.soon", "day", i.Detail)
	case "life.end_of_support":
		return of("life.end_of_support.ended", "day", i.Detail)
	case health.Firmware:
		// The versions that there are, and the wanted one.
		have, want, newer := health.CutFirmware(i.Detail)
		if want == "" {
			return i.Detail
		}
		if newer {
			return of("life.firmware.least", "have", have, "want", want)
		}
		return of("life.firmware.exact", "have", have, "want", want)
	case "power.single_source":
		// The detail is the level of the part, and after it the power supplies that give nothing.
		if _, out, ok := strings.Cut(i.Detail, " "); ok {
			return of("power.single_source.out", "part", out)
		}
		return of("power.single_source.n")
	case "power.failover_over":
		// The part whose failure would put it over, with how far over.
		return of("power.failover_over.if", "part", i.Detail)
	case "power.on_battery":
		// How long its battery lasts, when it says.
		if value == "" {
			return ""
		}
		return of("power.on_battery.left")
	case "power.battery_low":
		// Whether it is empty, and how full it is when it says.
		var out []string
		if i.Detail == "depleted" {
			out = append(out, of("power.battery_low.depleted"))
		}
		if value != "" {
			out = append(out, of("power.battery_low.charge"))
		}
		return strings.Join(out, ", ")
	case health.BankOver:
		// Of what it may carry, and the amps.
		out := []string{value, i.Detail}
		if value != "" && limit != "" {
			out[0] = of("limit")
		}
		return strings.Join(slices.DeleteFunc(out, func(s string) bool { return s == "" }), ", ")
	case health.SpareLow:
		return of("spare.low.n")
	case health.FilesystemFilling:
		// The value is the days left.
		if n == 0 {
			return of("filesystem.filling.today")
		}
		return of("filesystem.filling.n")
	case health.SecretOld:
		return of("secret.old.n")
	case health.DataDisk:
		out := []string{value}
		if limit != "" {
			out[0] = of("limit")
		}
		if i.Detail == "backup" {
			out = append(out, of("server.disk.backup"))
		}
		return strings.Join(out, ", ")
	}
	if slices.Contains(systemKinds, i.Code) {
		if v := of(i.Code + "." + i.Detail); v != "" {
			return v
		}
		if v := of("system." + i.Detail); v != "" {
			return v
		}
		return i.Detail
	}
	switch {
	case value != "" && limit != "":
		return of("limit")
	case value != "":
		return value
	}
	return i.Detail
}

// number writes a number with grouped thousands and at most digits decimals, without zeros at
// its end. Both languages write it the same way.
func number(n float64, digits int) string {
	// A half goes up, as the pages have it; FormatFloat takes the even neighbour.
	scale := math.Pow10(digits)
	s := strconv.FormatFloat(math.Round(math.Abs(n)*scale)/scale, 'f', digits, 64)
	whole, frac, _ := strings.Cut(s, ".")
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	if frac = strings.TrimRight(frac, "0"); frac != "" {
		whole += "." + frac
	}
	if n < 0 && strings.Trim(whole, "0.,") != "" {
		whole = "-" + whole
	}
	return whole
}

// withUnit writes a number in its unit, as the pages do.
func withUnit(lang string, n float64, unit string) string {
	switch unit {
	case "percent":
		return number(n, 1) + "%"
	case "celsius":
		return number(n, 1) + " °C"
	case "watts":
		return number(n, 1) + " W"
	case "kg":
		return number(n, 1) + " kg"
	case "rpm":
		return number(n, 0) + " RPM"
	case "volts":
		return number(n, 2) + " V"
	case "amps":
		return number(n, 2) + " A"
	case "hours":
		return duration(lang, n*3600)
	case "seconds":
		return duration(lang, n)
	case "mhz":
		if n >= 1000 {
			return number(n/1000, 2) + " GHz"
		}
		return number(n, 2) + " MHz"
	case "mbps":
		if n >= 1000 {
			return number(n/1000, 2) + " Gb/s"
		}
		return number(n, 2) + " Mb/s"
	case "bytes":
		return size(n)
	case "bytes_per_sec":
		return size(n) + "/s"
	}
	return number(n, 2)
}

// size writes bytes in the largest unit that leaves a number of at least one.
func size(n float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for math.Abs(n) >= 1024 && i < len(units)-1 {
		n, i = n/1024, i+1
	}
	if math.Abs(n) >= 100 {
		return number(n, 0) + " " + units[i]
	}
	return number(n, 1) + " " + units[i]
}

// duration writes seconds as the two largest units, and what is under a second as milliseconds.
func duration(lang string, seconds float64) string {
	names, gap := [4]string{"d", "h", "min", "s"}, " "
	if lang == "ko" {
		names, gap = [4]string{"일", "시간", "분", "초"}, ""
	}
	sign, s := "", math.Abs(seconds)
	if seconds < 0 {
		sign = "-"
	}
	if s < 1 {
		digits := 0
		if s*1000 < 10 {
			digits = 2
		}
		return sign + number(s*1000, digits) + " ms"
	}
	parts := []int64{int64(s) / 86400, int64(s) % 86400 / 3600, int64(s) % 3600 / 60, int64(s) % 60}
	first := 0
	for parts[first] == 0 {
		first++
	}
	var out []string
	for i := first; i < min(first+2, len(parts)); i++ {
		if parts[i] > 0 {
			out = append(out, strconv.FormatInt(parts[i], 10)+gap+names[i])
		}
	}
	return sign + strings.Join(out, " ")
}
