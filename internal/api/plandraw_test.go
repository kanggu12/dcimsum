package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// The plan as a picture is for anyone who may look at the plan, and holds what the room has.
func TestPlanAsPicture(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	look := e.user(a, "joon", "viewer")
	a.do("POST", "/sites", map[string]any{"name": "Main"}).want(t, 201)
	a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "서버룸 A/1", "width_mm": 10000, "depth_mm": 8000}).want(t, 201)
	a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A01", "x_mm": 600, "y_mm": 600}).want(t, 201)
	a.do("POST", "/room-objects", map[string]any{"room_id": 1, "kind": "label", "label": "<script>x</script>", "x_mm": 3000, "y_mm": 3000, "w_mm": 600, "d_mm": 600}).want(t, 201)
	r := look.do("GET", "/rooms/1/plan.svg?paint=fill&lang=ko", nil).want(t, 200)
	if got := r.header.Get("Content-Type"); got != "image/svg+xml" {
		t.Errorf("content type %q", got)
	}
	if got := r.header.Get("Content-Disposition"); got != "inline; filename*=UTF-8''%EC%84%9C%EB%B2%84%EB%A3%B8_a_1.svg" {
		t.Errorf("file name %q", got)
	}
	// Opened by itself it is a page of this server, and runs nothing.
	if got := r.header.Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") || !strings.Contains(got, "sandbox") {
		t.Errorf("policy %q", got)
	}
	svg := string(r.raw)
	for _, want := range []string{"서버룸 A/1", ">A01<", "공간 사용률", "&lt;script&gt;"} {
		if !strings.Contains(svg, want) {
			t.Errorf("the picture has no %q", want)
		}
	}
	if strings.Contains(svg, "<script>") {
		t.Error("a label got into the picture as it is")
	}
	if svg = string(look.do("GET", "/rooms/1/plan.svg?hide=racks,words", nil).want(t, 200).raw); strings.Contains(svg, ">A01<") || strings.Contains(svg, "script") {
		t.Error("what was to be left out is in it")
	}
	look.do("GET", "/rooms/1/plan.svg?hide=floor", nil).want(t, 422)
	look.do("GET", "/rooms/9/plan.svg", nil).want(t, 404)
	e.client().do("GET", "/rooms/1/plan.svg", nil).want(t, 401)
	// The API description says it is a picture, not JSON.
	b, _ := json.Marshal(e.srv.API().OpenAPI().Paths["/rooms/{id}/plan.svg"].Get.Responses["200"])
	if !strings.Contains(string(b), "image/svg+xml") || strings.Contains(string(b), "application/json") {
		t.Errorf("described as %s", b)
	}
}
