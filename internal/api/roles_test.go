package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// sessionOnly marks, beside its role, an operation that works only from a signed-in page and
// refuses a token of whatever scope.
const sessionOnly = ", session only"

// rolesNeeded is the role every operation needs, as it was decided. An operation that is not here
// fails the test below: whoever adds one writes down who may call it, apart from the code that
// declares it, so that a role typed wrong there is noticed.
var rolesNeeded = map[string]string{
	"GET /access-paths":                          operator,
	"POST /access-paths":                         admin,
	"GET /access-paths/{id}":                     operator,
	"PUT /access-paths/{id}":                     admin,
	"DELETE /access-paths/{id}":                  admin,
	"GET /gateways":                              viewer,
	"POST /gateways":                             admin,
	"GET /gateways/{id}":                         viewer,
	"PUT /gateways/{id}":                         admin,
	"DELETE /gateways/{id}":                      admin,
	"POST /gateways/{id}/token":                  admin,
	"GET /gateway/link":                          public,
	"GET /alert-channels":                        operator,
	"POST /alert-channels":                       admin,
	"GET /alert-channels/{id}":                   operator,
	"PUT /alert-channels/{id}":                   admin,
	"DELETE /alert-channels/{id}":                admin,
	"POST /alert-channels/test":                  admin,
	"POST /alert-channels/preview":               admin,
	"POST /alert-channels/choices":               admin,
	"POST /alert-channels/{id}/test":             admin,
	"GET /alert-sends":                           operator,
	"GET /alert-sends/{id}":                      operator,
	"POST /alert-sends/{id}/resend":              admin,
	"GET /audit":                                 operator,
	"GET /audit/actors":                          operator,
	"GET /audit/{id}":                            operator,
	"POST /auth/login":                           public,
	"GET /auth/oidc/callback":                    public,
	"GET /auth/oidc/{id}/start":                  public,
	"GET /auth/saml/metadata":                    public,
	"GET /auth/saml/{id}/start":                  public,
	"POST /auth/saml/acs":                        public,
	"GET /auth/saml/finish":                      public,
	"POST /auth/logout":                          viewer,
	"GET /auth/me":                               viewer,
	"PUT /auth/password":                         viewer + sessionOnly,
	"PUT /auth/prefs":                            viewer,
	"POST /auth/second-step":                     viewer + sessionOnly,
	"PUT /auth/second-step":                      viewer + sessionOnly,
	"POST /auth/second-step/off":                 viewer + sessionOnly,
	"POST /auth/second-step/codes":               viewer + sessionOnly,
	"GET /backups":                               admin,
	"GET /storage":                               admin,
	"POST /storage/measure":                      admin,
	"POST /storage/compact":                      admin,
	"POST /backups":                              admin,
	"GET /backups/{name}":                        admin,
	"DELETE /backups/{name}":                     admin,
	"GET /cables":                                viewer,
	"POST /cables":                               operator,
	"POST /cables/connect":                       operator,
	"GET /cables/links":                          viewer,
	"GET /cables/map":                            viewer,
	"GET /cables/{id}":                           viewer,
	"PUT /cables/{id}":                           operator,
	"DELETE /cables/{id}":                        operator,
	"POST /collect":                              operator,
	"GET /credential-rules":                      operator,
	"POST /credential-rules":                     admin,
	"POST /credential-rules/preview":             operator,
	"GET /credential-rules/{id}":                 operator,
	"PUT /credential-rules/{id}":                 admin,
	"DELETE /credential-rules/{id}":              admin,
	"GET /consoles":                              operator,
	"GET /devices/{id}/serial-log":               operator,
	"GET /devices/{id}/serial-log/file":          operator,
	"DELETE /consoles/{id}":                      operator,
	"GET /consoles/{id}/stream":                  operator,
	"POST /devices/{id}/consoles":                operator,
	"GET /credentials":                           operator,
	"POST /credentials":                          admin,
	"GET /credentials/paused":                    operator,
	"GET /credentials/{id}":                      operator,
	"PUT /credentials/{id}":                      admin,
	"DELETE /credentials/{id}":                   admin,
	"GET /credentials/{id}/uses":                 operator,
	"POST /credentials/test":                     admin,
	"GET /snmp/facts":                            operator,
	"GET /snmp/definitions":                      operator,
	"POST /snmp/definitions":                     admin,
	"GET /snmp/definitions/{id}":                 operator,
	"PUT /snmp/definitions/{id}":                 admin,
	"DELETE /snmp/definitions/{id}":              admin,
	"POST /snmp/try":                             admin,
	"POST /snmp/walk":                            admin,
	"GET /secret-stores":                         operator,
	"POST /secret-stores":                        admin,
	"POST /secret-stores/test":                   admin,
	"GET /secret-stores/{id}":                    operator,
	"PUT /secret-stores/{id}":                    admin,
	"DELETE /secret-stores/{id}":                 admin,
	"POST /secret-stores/{id}/read":              operator,
	"POST /credentials/{id}/release":             operator,
	"GET /device-models":                         viewer,
	"GET /fields":                                viewer,
	"POST /fields":                               admin,
	"POST /fields/order":                         admin,
	"GET /fields/{id}":                           viewer,
	"PUT /fields/{id}":                           admin,
	"DELETE /fields/{id}":                        admin,
	"GET /devices":                               viewer,
	"POST /devices":                              operator,
	"POST /devices/batch":                        operator,
	"POST /devices/bulk":                         operator,
	"POST /devices/delete":                       operator,
	"POST /devices/credentials":                  admin,
	"GET /devices/export":                        viewer,
	"POST /devices/move":                         operator,
	"POST /devices/reach/confirm":                admin,
	"GET /devices/{id}":                          viewer,
	"PUT /devices/{id}":                          operator,
	"DELETE /devices/{id}":                       operator,
	"GET /devices/{id}/changes":                  viewer,
	"POST /devices/{id}/check":                   operator,
	"GET /devices/{id}/credentials":              operator,
	"PUT /devices/{id}/credentials/{purpose}":    admin,
	"GET /devices/{id}/answer":                   operator,
	"GET /devices/{id}/facts":                    viewer,
	"GET /devices/{id}/graph":                    viewer,
	"GET /devices/{id}/macs":                     viewer,
	"GET /devices/{id}/pdu":                      viewer,
	"GET /devices/{id}/ports":                    viewer,
	"GET /devices/{id}/power":                    operator,
	"GET /devices/{id}/raw/{source}":             operator,
	"GET /devices/{id}/runs":                     viewer,
	"GET /drift":                                 viewer,
	"POST /drift/accept":                         operator,
	"GET /drift/duplicates":                      viewer,
	"GET /drift/outliers":                        viewer,
	"GET /devices/compare":                       viewer,
	"GET /events":                                viewer,
	"GET /example":                               admin,
	"POST /example/remove":                       admin,
	"GET /export":                                operator,
	"GET /export/ansible":                        operator,
	"GET /export/ssh-config":                     operator,
	"GET /facts":                                 viewer,
	"GET /graph":                                 viewer,
	"GET /graph/racks":                           viewer,
	"GET /racks/{id}/graph":                      viewer,
	"GET /health":                                public,
	"GET /host-keys":                             operator,
	"DELETE /host-keys/{id}":                     admin,
	"POST /host-keys/{id}/accept":                admin,
	"POST /import":                               admin,
	"POST /import/netbox":                        admin,
	"POST /import/table":                         operator,
	"GET /info":                                  public,
	"GET /issues":                                viewer,
	"GET /issues/graph":                          viewer,
	"GET /monitoring/systems":                    viewer,
	"GET /monitoring/bmcs":                       viewer,
	"GET /monitoring/reads":                      viewer,
	"GET /monitoring/activity":                   viewer,
	"GET /device-events":                         viewer,
	"GET /device-events/graph":                   viewer,
	"GET /devices/{id}/timeline":                 viewer,
	"GET /devices/{id}/forecast":                 viewer,
	"POST /issues/ack":                           operator,
	"GET /limits":                                viewer,
	"PUT /limits/{scope}/{id}":                   operator,
	"POST /issues/{id}/ack":                      operator,
	"GET /identity-providers":                    admin,
	"POST /identity-providers":                   admin + sessionOnly,
	"GET /identity-providers/{id}":               admin,
	"PUT /identity-providers/{id}":               admin + sessionOnly,
	"DELETE /identity-providers/{id}":            admin + sessionOnly,
	"POST /identity-providers/{id}/test":         admin + sessionOnly,
	"POST /identity-providers/{id}/tries":        admin + sessionOnly,
	"GET /identity-providers/{id}/tries/{try}":   admin,
	"GET /saml":                                  admin,
	"POST /saml/keys":                            admin + sessionOnly,
	"DELETE /saml/keys/{id}":                     admin + sessionOnly,
	"POST /saml/metadata":                        admin + sessionOnly,
	"GET /jobs":                                  viewer,
	"GET /jobs/{id}":                             viewer,
	"POST /jobs/{id}/cancel":                     operator,
	"GET /jobs/{id}/runs":                        viewer,
	"GET /metrics":                               viewer,
	"GET /netbox-runs/{id}":                      admin,
	"GET /netboxes":                              admin,
	"POST /netboxes":                             admin,
	"POST /netboxes/preview":                     admin,
	"GET /netboxes/{id}":                         admin,
	"PUT /netboxes/{id}":                         admin,
	"DELETE /netboxes/{id}":                      admin,
	"POST /netboxes/{id}/preview":                admin,
	"POST /netboxes/{id}/run":                    admin,
	"GET /netboxes/{id}/runs":                    admin,
	"GET /overview":                              viewer,
	"GET /photos":                                viewer,
	"POST /photos":                               operator,
	"GET /photos/{id}":                           viewer,
	"PUT /photos/{id}":                           operator,
	"DELETE /photos/{id}":                        operator,
	"GET /photos/{id}/file":                      viewer,
	"GET /photos/{id}/thumbnail":                 viewer,
	"POST /pictures":                             operator,
	"GET /pictures/{key}":                        viewer,
	"POST /power":                                operator,
	"GET /power/actions":                         viewer,
	"POST /power/signed-in":                      operator,
	"GET /views":                                 viewer,
	"POST /views":                                viewer,
	"GET /views/{id}":                            viewer,
	"PUT /views/{id}":                            viewer,
	"DELETE /views/{id}":                         viewer,
	"GET /work-orders":                           viewer,
	"POST /work-orders":                          operator,
	"GET /work-orders/people":                    viewer,
	"GET /work-orders/{id}":                      viewer,
	"PUT /work-orders/{id}":                      operator,
	"DELETE /work-orders/{id}":                   operator,
	"POST /work-orders/{id}/ticket":              operator,
	"POST /work-orders/{id}/steps":               operator,
	"POST /work-orders/{id}/steps/batch":         operator,
	"POST /work-orders/{id}/steps/order":         operator,
	"PUT /work-orders/{id}/steps/{step}":         operator,
	"PUT /work-orders/{id}/steps/{step}/text":    operator,
	"DELETE /work-orders/{id}/steps/{step}":      operator,
	"POST /work-orders/{id}/steps/{step}/cables": operator,
	"POST /work-orders/{id}/steps/{step}/done":   operator,
	"POST /work-orders/{id}/steps/{step}/undo":   operator,
	"GET /rack-checks":                           viewer,
	"GET /rack-checks/racks":                     viewer,
	"GET /rack-checks/{id}":                      viewer,
	"POST /rack-checks":                          operator,
	"PUT /rack-checks/{id}/marks/{device}":       operator,
	"POST /rack-checks/{id}/found":               operator,
	"DELETE /rack-checks/{id}/items/{item}":      operator,
	"POST /rack-checks/{id}/end":                 operator,
	"DELETE /rack-checks/{id}":                   operator,
	"POST /rack-checks/{id}/items/{item}/settle": operator,
	"GET /prefixes":                              viewer,
	"POST /prefixes":                             operator,
	"GET /prefixes/{id}":                         viewer,
	"PUT /prefixes/{id}":                         operator,
	"DELETE /prefixes/{id}":                      operator,
	"GET /prefixes/{id}/addresses":               viewer,
	"GET /presence":                              viewer,
	"GET /calendar":                              viewer,
	"POST /calendar":                             viewer,
	"DELETE /calendar":                           viewer,
	"GET /calendar/{key}/maintenance.ics":        public,
	"GET /clusters":                              viewer,
	"POST /clusters":                             admin,
	"GET /clusters/{id}":                         viewer,
	"PUT /clusters/{id}":                         admin,
	"DELETE /clusters/{id}":                      admin,
	"POST /clusters/test":                        admin,
	"POST /clusters/{id}/read":                   operator,
	"GET /cluster-nodes":                         viewer,
	"PUT /cluster-nodes/{id}/device":             operator,
	"GET /quiet-times":                           viewer,
	"POST /quiet-times":                          operator,
	"GET /quiet-times/{id}":                      viewer,
	"PUT /quiet-times/{id}":                      operator,
	"DELETE /quiet-times/{id}":                   operator,
	"POST /quiet-times/{id}/end":                 operator,
	"GET /racks":                                 viewer,
	"POST /racks":                                operator,
	"GET /racks/{id}":                            viewer,
	"PUT /racks/{id}":                            operator,
	"DELETE /racks/{id}":                         operator,
	"POST /racks/{id}/copy":                      operator,
	"GET /racks/{id}/image":                      viewer,
	"GET /racks/{id}/uplinks":                    viewer,
	"GET /reservations":                          viewer,
	"POST /reservations":                         operator,
	"GET /reservations/{id}":                     viewer,
	"PUT /reservations/{id}":                     operator,
	"DELETE /reservations/{id}":                  operator,
	"GET /roles":                                 viewer,
	"POST /roles":                                operator,
	"GET /roles/{id}":                            viewer,
	"PUT /roles/{id}":                            operator,
	"DELETE /roles/{id}":                         operator,
	"GET /room-objects":                          viewer,
	"POST /room-objects":                         operator,
	"GET /room-objects/{id}":                     viewer,
	"PUT /room-objects/{id}":                     operator,
	"DELETE /room-objects/{id}":                  operator,
	"GET /rooms":                                 viewer,
	"POST /rooms":                                operator,
	"GET /rooms/{id}":                            viewer,
	"PUT /rooms/{id}":                            operator,
	"DELETE /rooms/{id}":                         admin,
	"POST /rooms/{id}/layout":                    operator,
	"GET /rooms/{id}/picture":                    viewer,
	"PUT /rooms/{id}/picture":                    operator,
	"DELETE /rooms/{id}/picture":                 operator,
	"GET /rooms/{id}/plan.svg":                   viewer,
	"PUT /rooms/{id}/presence":                   viewer,
	"DELETE /rooms/{id}/presence":                viewer,
	"POST /rooms/{id}/racks":                     operator,
	"GET /scan":                                  operator,
	"POST /scan":                                 admin,
	"GET /scan/networks":                         admin,
	"POST /scan/add":                             operator,
	"POST /scan/addresses":                       operator,
	"GET /settings":                              viewer,
	"PUT /settings":                              admin,
	"GET /setup":                                 public,
	"POST /setup/admin":                          public,
	"POST /setup/finish":                         admin,
	"PUT /setup/install":                         admin,
	"GET /sites":                                 viewer,
	"POST /sites":                                operator,
	"GET /sites/{id}":                            viewer,
	"PUT /sites/{id}":                            operator,
	"DELETE /sites/{id}":                         admin,
	"GET /tls-pins":                              operator,
	"DELETE /tls-pins/{id}":                      admin,
	"POST /tls-pins/{id}/accept":                 admin,
	"GET /tokens":                                viewer,
	"POST /tokens":                               viewer + sessionOnly,
	"DELETE /tokens/{id}":                        viewer,
	"GET /users":                                 admin,
	"POST /users":                                admin + sessionOnly,
	"GET /users/{id}":                            admin,
	"PUT /users/{id}":                            admin + sessionOnly,
	"DELETE /users/{id}":                         admin + sessionOnly,
	"PUT /users/{id}/password":                   admin + sessionOnly,
	"DELETE /users/{id}/second-step":             admin + sessionOnly,
	"GET /wall":                                  viewer,
	"GET /opendcims":                             admin,
	"POST /opendcims":                            admin,
	"POST /opendcims/try":                        admin,
	"GET /opendcims/{id}":                        admin,
	"PUT /opendcims/{id}":                        admin,
	"DELETE /opendcims/{id}":                     admin,
	"POST /opendcims/{id}/import":                admin,
	"GET /kvm":                                   operator,
	"DELETE /kvm/{id}":                           operator,
	"GET /kvm/{id}/stream":                       operator,
	"POST /devices/{id}/kvm":                     operator,
	"POST /power/nodes":                          viewer,
	"POST /power/outlets":                        viewer,
	"POST /power/put-back":                       operator,
	"GET /power/steps":                           viewer,
	"GET /warranties":                            viewer,
	"POST /device-models":                        operator,
	"GET /device-models/{id}":                    viewer,
	"PUT /device-models/{id}":                    operator,
	"DELETE /device-models/{id}":                 operator,
	"GET /device-models/export":                  viewer,
	"GET /device-models/facts":                   viewer,
	"GET /device-models/library":                 viewer,
	"GET /device-models/makers":                  viewer,
	"POST /device-models/fill":                   operator,
	"GET /devices/{id}/trace":                    viewer,
	"GET /cables/{id}/trace":                     viewer,
	"GET /labels":                                viewer,
	"GET /labels/export":                         viewer,
	"POST /labels/try":                           viewer,
	"GET /label-templates":                       viewer,
	"POST /label-templates":                      operator,
	"GET /label-templates/{id}":                  viewer,
	"PUT /label-templates/{id}":                  operator,
	"DELETE /label-templates/{id}":               operator,
	"GET /label-fields":                          viewer,
	"GET /label-printers":                        viewer,
	"POST /label-printers":                       admin,
	"GET /label-printers/{id}":                   viewer,
	"PUT /label-printers/{id}":                   admin,
	"DELETE /label-printers/{id}":                admin,
	"POST /label-printers/{id}/print":            operator,
	"GET /space":                                 viewer,
	"GET /device-models/draw":                    viewer,
	"GET /rack-reservations":                     viewer,
	"GET /rack-reservations/export":              viewer,
	"POST /rack-reservations":                    operator,
	"POST /rack-reservations/batch":              operator,
	"POST /rack-reservations/extend":             operator,
	"POST /rack-reservations/delete":             operator,
	"GET /rack-reservations/{id}":                viewer,
	"PUT /rack-reservations/{id}":                operator,
	"DELETE /rack-reservations/{id}":             operator,
	"GET /spares":                                viewer,
	"GET /devices/{id}/parts":                    viewer,
	"GET /rmas":                                  viewer,
	"GET /rmas/export":                           viewer,
	"POST /rmas":                                 operator,
	"GET /rmas/{id}":                             viewer,
	"PUT /rmas/{id}":                             operator,
	"DELETE /rmas/{id}":                          operator,
	"POST /rmas/{id}/steps":                      operator,
	"POST /rmas/{id}/notes":                      operator,
	"DELETE /rmas/{id}/notes/{note}":             operator,
	"GET /rcas":                                  viewer,
	"GET /rcas/export":                           viewer,
	"GET /rcas/suggest":                          viewer,
	"GET /rcas/actions":                          viewer,
	"GET /rcas/analysis":                         viewer,
	"POST /rcas":                                 operator,
	"GET /rcas/{id}":                             viewer,
	"PUT /rcas/{id}":                             operator,
	"DELETE /rcas/{id}":                          operator,
	"POST /rcas/{id}/gather":                     operator,
	"POST /rcas/{id}/actions/{nr}":               operator,
	"POST /rcas/{id}/entries":                    operator,
	"POST /rcas/{id}/entries/{entry}":            operator,
	"DELETE /rcas/{id}/entries/{entry}":          operator,
	"GET /disposals":                             viewer,
	"GET /disposals/export":                      viewer,
	"POST /disposals":                            operator,
	"POST /disposals/batch":                      operator,
	"POST /disposals/finish":                     operator,
	"GET /firmware":                              viewer,
	"GET /firmware/devices":                      viewer,
	"GET /firmware/export":                       viewer,
	"POST /firmware/wants":                       operator,
	"GET /firmware/wants/{id}":                   viewer,
	"PUT /firmware/wants/{id}":                   operator,
	"DELETE /firmware/wants/{id}":                operator,
	"GET /disposals/{id}":                        viewer,
	"PUT /disposals/{id}":                        operator,
	"DELETE /disposals/{id}":                     operator,
	"GET /servers":                               viewer,
	"GET /search":                                viewer,
	"GET /spares/moves":                          viewer,
	"POST /spares":                               operator,
	"GET /spares/{id}":                           viewer,
	"PUT /spares/{id}":                           operator,
	"DELETE /spares/{id}":                        operator,
	"POST /spares/{id}/take":                     operator,
	"POST /spares/{id}/put":                      operator,
	"GET /power":                                 viewer,
	"GET /power/failure":                         viewer,
	"GET /plant":                                 viewer,
	"GET /power/sources":                         viewer,
	"POST /power/sources":                        operator,
	"GET /power/sources/{id}":                    viewer,
	"PUT /power/sources/{id}":                    operator,
	"DELETE /power/sources/{id}":                 operator,
	"GET /power/panels":                          viewer,
	"POST /power/panels":                         operator,
	"GET /power/panels/{id}":                     viewer,
	"PUT /power/panels/{id}":                     operator,
	"POST /power/panels/{id}/circuits":           operator,
	"POST /power/build":                          operator,
	"DELETE /power/panels/{id}":                  operator,
	"GET /power/circuits":                        viewer,
	"POST /power/circuits":                       operator,
	"GET /power/circuits/{id}":                   viewer,
	"PUT /power/circuits/{id}":                   operator,
	"DELETE /power/circuits/{id}":                operator,
	"GET /devices/{id}/feeds":                    viewer,
	"PUT /devices/{id}/circuit":                  operator,
	"GET /teams":                                 viewer,
	"GET /teams/{id}":                            viewer,
	"GET /reliability":                           viewer,
	"GET /reliability/export":                    viewer,
	"GET /reliability/targets":                   viewer,
	"PUT /reliability/targets":                   operator,
	"GET /energy":                                viewer,
	"GET /energy/export":                         viewer,
	"GET /energy/meters":                         viewer,
	"GET /energy/meters/devices":                 viewer,
	"PUT /energy/meters":                         operator,
	"GET /energy/bills":                          viewer,
	"PUT /energy/bills":                          operator,
	"GET /teams/usage":                           viewer,
	"GET /teams/usage/export":                    viewer,
	"POST /teams":                                admin,
	"PUT /teams/{id}":                            admin,
	"POST /teams/assign":                         operator,
	"DELETE /teams/{id}":                         admin,
}

// sessionOnlyBodies are what the operations that refuse a token are asked with: a body is checked
// before the operation sees who asks, and one left out would be refused for that instead.
var sessionOnlyBodies = map[string]any{
	"PUT /auth/password":                 map[string]any{"current": "correct horse battery", "new": "another long password"},
	"POST /auth/second-step":             map[string]any{},
	"PUT /auth/second-step":              map[string]any{"code": "123456"},
	"POST /auth/second-step/off":         map[string]any{"code": "123456"},
	"POST /auth/second-step/codes":       map[string]any{"code": "123456"},
	"POST /tokens":                       map[string]any{"name": "more", "scope": "viewer"},
	"POST /identity-providers":           map[string]any{"name": "more", "kind": "ldap", "enabled": true},
	"PUT /identity-providers/{id}":       map[string]any{"name": "more", "kind": "ldap", "enabled": true},
	"POST /identity-providers/{id}/test": map[string]any{},
	"POST /saml/metadata":                map[string]any{"url": "https://sso.example.com/metadata"},
	"POST /users":                        map[string]any{"username": "more", "password": "a long password", "role": "admin"},
	"PUT /users/{id}":                    map[string]any{"display_name": "", "role": "admin", "disabled": false},
	"PUT /users/{id}/password":           map[string]any{"password": "another long password"},
}

// pathParam is a parameter in an operation's path.
var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// Every operation asks for the role written in rolesNeeded: nobody gets in without a sign-in, one
// role less is refused, and the role itself is let through.
func TestEveryOperationNeedsItsRole(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	// The setting that says who may open consoles is looked at apart (TestConsoleRole).
	a.consoles(t, operator)
	// Tokens stand for the roles: they need no CSRF value, whose own refusal is a 403 as well.
	who := map[string]*client{public: e.client(), viewer: e.tokenOf(a, viewer), operator: e.tokenOf(a, operator), admin: e.tokenOf(a, admin)}
	// The role below each: the highest one that must be refused.
	below := map[string]string{operator: viewer, admin: operator}
	// ask sends a request and returns the status and, for a refusal, the code. The body of a good
	// answer is left unread, as the event stream's has no end.
	ask := func(c *client, method, path string, body any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		// Something that is not there, so that what is let through deletes nothing the test uses.
		req, _ := http.NewRequest(method, e.ts.URL+pathParam.ReplaceAllString(path, "999999"), rd)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		res, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var p struct{ Code string }
		if res.StatusCode >= 400 {
			json.NewDecoder(res.Body).Decode(&p)
		}
		return res.StatusCode, p.Code
	}
	seen := map[string]bool{}
	for path, item := range e.srv.API().OpenAPI().Paths {
		for _, o := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Patch, item.Head, item.Options, item.Trace} {
			if o == nil {
				continue
			}
			name := o.Method + " " + path
			seen[name] = true
			need, ok := rolesNeeded[name]
			if !ok {
				t.Errorf("%s (%s) is not in rolesNeeded: decide who may call it and write it there", name, o.OperationID)
				continue
			}
			role, fromPage := strings.CutSuffix(need, sessionOnly)
			if declared, _ := o.Metadata["role"].(string); declared != role {
				t.Errorf("%s is declared for %q and decided for %q", name, declared, role)
			}
			st, code := ask(who[public], o.Method, path, nil)
			if role == public {
				// It may well refuse an empty request, but not for want of a sign-in.
				if st == http.StatusUnauthorized || st == http.StatusForbidden {
					t.Errorf("%s without a sign-in: %d %s, want an answer", name, st, code)
				}
				continue
			}
			if st != http.StatusUnauthorized || code != "unauthorized" {
				t.Errorf("%s without a sign-in: %d %s, want 401", name, st, code)
			}
			if lower, ok := below[role]; ok {
				if st, code := ask(who[lower], o.Method, path, nil); st != http.StatusForbidden || code != "forbidden" {
					t.Errorf("%s as %s: %d %s, want 403", name, lower, st, code)
				}
			}
			if fromPage {
				// The highest token there is, so that only its being a token can be the reason.
				if st, code := ask(who[admin], o.Method, path, sessionOnlyBodies[name]); st != http.StatusForbidden || code != "forbidden" {
					t.Errorf("%s with an admin's token: %d %s, want 403", name, st, code)
				}
				continue
			}
			// An empty request: it is refused for what it lacks, or answered, but not for the role.
			if st, code := ask(who[role], o.Method, path, nil); st == http.StatusUnauthorized || st == http.StatusForbidden {
				t.Errorf("%s as %s: %d %s, want it let in", name, role, st, code)
			}
		}
	}
	// What was taken out of the API goes out of the table too, or it would speak for the next
	// operation of that name.
	for name := range rolesNeeded {
		if !seen[name] {
			t.Errorf("%s is in rolesNeeded and not in the API", name)
		}
	}
}
