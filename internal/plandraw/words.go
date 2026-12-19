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
		"plan.paint.by.health": "Health", "plan.paint.by.status": "Device status", "plan.paint.by.role": "Role", "plan.paint.by.power": "Power",
		"plan.paint.by.temp": "Inlet temperature", "plan.paint.by.drift": "Drift", "plan.paint.by.fill": "Units used",
		"plan.paint.empty": "No devices", "plan.paint.idle": "Not in service", "health.critical": "Critical", "health.warning": "Warning", "health.ok": "Healthy", "health.unknown": "Not known",
		"plan.paint.no_role": "No role", "plan.paint.over": "Over its budget",
		"plan.paint.on": "All on", "plan.paint.some_off": "Some off", "plan.paint.off": "All off", "plan.paint.no_reading": "No reading",
		"plan.paint.hot": "{n} °C and over", "plan.paint.warm": "{from} to {to} °C", "plan.paint.cool": "Under {n} °C",
		"plan.paint.differs": "Differs from record", "plan.paint.same": "Matches record",
		"plan.paint.full": "90% or more", "plan.paint.part": "Under 90%",
		"plan.legend.level.budget": "Side bar: share of the budget", "plan.legend.level.most": "Side bar: share of the most, {kw} kW",
		"plan.legend.level.temp": "Colour: {from} to {to} °C", "plan.legend.note.health": "Number: with issues", "plan.legend.note.status": "Number: failed", "plan.legend.note.drift": "Number: differing",
		"status.failed": "Failed", "status.decommissioning": "Decommissioning", "status.offline": "Offline",
		"status.staged": "Staged", "status.planned": "Planned", "status.active": "Active",
		"plan.room.size_tiles": "{w} × {d} m, tiles of {tile} mm",
		"plan.obj.cooling":     "Cooling unit", "plan.obj.ups": "UPS", "plan.obj.zone": "Zone", "plan.obj.other": "Other",
		"plan.obj.panel": "Power panel", "plan.obj.fan": "Circulator",
	},
	"ko": {
		"plan.paint.by.health": "진단", "plan.paint.by.status": "장비 상태", "plan.paint.by.role": "역할", "plan.paint.by.power": "전원",
		"plan.paint.by.temp": "흡기 온도", "plan.paint.by.drift": "차이", "plan.paint.by.fill": "U 사용",
		"plan.paint.empty": "장비 없음", "plan.paint.idle": "운영 안 함", "health.critical": "심각", "health.warning": "주의", "health.ok": "이상 없음", "health.unknown": "확인 안 됨",
		"plan.paint.no_role": "역할 없음", "plan.paint.over": "예산 넘음",
		"plan.paint.on": "모두 켜짐", "plan.paint.some_off": "일부 꺼짐", "plan.paint.off": "모두 꺼짐", "plan.paint.no_reading": "값 없음",
		"plan.paint.hot": "{n} °C 이상", "plan.paint.warm": "{from}-{to} °C", "plan.paint.cool": "{n} °C 미만",
		"plan.paint.differs": "기록과 다름", "plan.paint.same": "기록과 같음",
		"plan.paint.full": "90% 이상", "plan.paint.part": "90% 미만",
		"plan.legend.level.budget": "옆 막대: 예산 대비", "plan.legend.level.most": "옆 막대: 최대 {kw} kW 대비",
		"plan.legend.level.temp": "색: {from}-{to} °C", "plan.legend.note.health": "숫자: 문제 있는 장비 수", "plan.legend.note.status": "숫자: 실패 장비 수", "plan.legend.note.drift": "숫자: 기록과 다른 장비 수",
		"status.failed": "실패", "status.decommissioning": "해체", "status.offline": "오프라인",
		"status.staged": "준비", "status.planned": "계획", "status.active": "정상",
		"plan.room.size_tiles": "{w} × {d} m, 타일 {tile} mm",
		"plan.obj.cooling":     "냉방기", "plan.obj.ups": "UPS", "plan.obj.zone": "구역", "plan.obj.other": "기타",
		"plan.obj.panel": "분전반", "plan.obj.fan": "서큘레이터",
	},
}
