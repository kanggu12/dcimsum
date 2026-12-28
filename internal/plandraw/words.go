package plandraw

import (
	"fmt"
	"strings"
)

// words are the words of one language, under the names they have on the page.
type words map[string]string

// Langs are the languages a plan can be written in.
var Langs = []string{"en", "ko"}

// of is a line with its values put in: pairs of a name and a value.
func (w words) of(key string, pairs ...any) string {
	out := w[key]
	for i := 0; i+1 < len(pairs); i += 2 {
		out = strings.ReplaceAll(out, fmt.Sprintf("{%v}", pairs[i]), fmt.Sprint(pairs[i+1]))
	}
	return out
}

// Each is a line of the page's own words (web/src/i18n), which a test compares them with.
var langs = map[string]words{
	"en": {
		"plan.paint.by.health": "Health", "plan.paint.by.status": "Device status", "plan.paint.by.role": "Role", "plan.paint.by.team": "Team", "teams.none": "No team", "plan.paint.by.power": "Power",
		"plan.paint.by.temp": "Inlet temperature", "plan.paint.by.drift": "Drift", "plan.paint.by.fill": "Space used", "plan.paint.by.cluster": "Cluster state",
		"plan.paint.empty": "No devices", "plan.paint.idle": "Not in service", "health.critical": "Critical", "health.warning": "Warning", "health.ok": "Healthy", "health.unknown": "Unknown",
		"plan.paint.no_role": "No role", "plan.paint.over": "Over budget",
		"plan.paint.on": "All on", "plan.paint.some_off": "Some off", "plan.paint.off": "All off", "plan.paint.no_reading": "No reading",
		"plan.paint.by.weight": "Weight", "plan.paint.over_weight": "Over the weight limit", "plan.paint.weighed": "All weights known", "plan.paint.some_unweighed": "Some without a weight",
		"plan.paint.unweighed": "No weights", "plan.legend.level.limit": "Side bar: weight against the limit", "plan.legend.level.heaviest": "Side bar: weight against the heaviest, {kg} kg",
		"plan.paint.hot": "{n} °C or more", "plan.paint.warm": "{from} to {to} °C", "plan.paint.cool": "Under {n} °C",
		"plan.paint.differs": "Mismatch", "plan.paint.same": "Match",
		"plan.paint.full": "90% or more", "plan.paint.part": "Under 90%", "plan.legend.devices": "{n} devices", "plan.paint.no_node": "No cluster nodes",
		"node.state.down": "Down", "node.state.firing": "Alert firing", "node.state.drained": "Drained", "node.state.unknown": "Unknown", "node.state.ready": "Ready",
		"plan.legend.level.budget": "Side bar: power against the budget", "plan.legend.level.most": "Side bar: power against the highest, {kw} kW",
		"plan.legend.level.temp": "Color: {from} to {to} °C", "rack.legend.reserved": "Reserved", "plan.legend.note.health": "Number: devices with issues", "plan.legend.note.status": "Number: failed devices", "plan.legend.note.drift": "Number: devices with mismatches", "plan.legend.note.cluster": "Number: nodes in that state",
		"status.failed": "Failed", "status.decommissioning": "Decommissioning", "status.offline": "Offline",
		"status.staged": "Staged", "status.planned": "Planned", "status.active": "Active",
		"plan.room.size_tiles": "{w} × {d} m, tiles of {tile} mm", "plan.layers.dims": "Dimensions (mm)",
		"plan.obj.cooling":     "Cooling unit", "plan.obj.ups": "UPS", "plan.obj.zone": "Zone", "plan.obj.other": "Other",
		"plan.obj.panel": "Power panel", "plan.obj.fan": "Fan",
	},
	"ko": {
		"plan.paint.by.health": "진단", "plan.paint.by.status": "장비 상태", "plan.paint.by.role": "역할", "plan.paint.by.team": "팀", "teams.none": "팀 없음", "plan.paint.by.power": "전원",
		"plan.paint.by.temp": "흡기 온도", "plan.paint.by.drift": "정합성", "plan.paint.by.fill": "공간 사용률", "plan.paint.by.cluster": "클러스터 상태",
		"plan.paint.empty": "장비 없음", "plan.paint.idle": "미운영", "health.critical": "심각", "health.warning": "주의", "health.ok": "이상 없음", "health.unknown": "확인 안 됨",
		"plan.paint.no_role": "역할 없음", "plan.paint.over": "예산 초과",
		"plan.paint.on": "모두 켜짐", "plan.paint.some_off": "일부 꺼짐", "plan.paint.off": "모두 꺼짐", "plan.paint.no_reading": "측정값 없음",
		"plan.paint.by.weight": "무게", "plan.paint.over_weight": "최대 하중 초과", "plan.paint.weighed": "모두 입력됨", "plan.paint.some_unweighed": "일부 무게 없음",
		"plan.paint.unweighed": "무게 없음", "plan.legend.level.limit": "측면 막대: 최대 하중 대비 무게", "plan.legend.level.heaviest": "측면 막대: 최댓값 {kg} kg 대비 무게",
		"plan.paint.hot": "{n} °C 이상", "plan.paint.warm": "{from}~{to} °C", "plan.paint.cool": "{n} °C 미만",
		"plan.paint.differs": "불일치 있음", "plan.paint.same": "일치",
		"plan.paint.full": "90% 이상", "plan.paint.part": "90% 미만", "plan.legend.devices": "장비 {n}대", "plan.paint.no_node": "클러스터 노드 없음",
		"node.state.down": "다운", "node.state.firing": "알림 발생", "node.state.drained": "스케줄링 제외", "node.state.unknown": "확인 안 됨", "node.state.ready": "사용 가능",
		"plan.legend.level.budget": "측면 막대: 예산 대비 전력", "plan.legend.level.most": "측면 막대: 최댓값 {kw} kW 대비 전력",
		"plan.legend.level.temp": "색상: {from}~{to} °C", "rack.legend.reserved": "예약됨", "plan.legend.note.health": "숫자: 이슈 있는 장비 수", "plan.legend.note.status": "숫자: 상태가 실패인 장비 수", "plan.legend.note.drift": "숫자: 정보가 불일치하는 장비 수", "plan.legend.note.cluster": "숫자: 해당 상태의 노드 수",
		"status.failed": "실패", "status.decommissioning": "해체", "status.offline": "오프라인",
		"status.staged": "준비", "status.planned": "계획", "status.active": "운영 중",
		"plan.room.size_tiles": "{w} × {d} m, 타일 {tile} mm", "plan.layers.dims": "치수 (mm)",
		"plan.obj.cooling":     "냉방기", "plan.obj.ups": "UPS", "plan.obj.zone": "구역", "plan.obj.other": "기타",
		"plan.obj.panel": "분전반", "plan.obj.fan": "서큘레이터",
	},
}
