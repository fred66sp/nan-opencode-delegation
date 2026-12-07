package aifops

import (
	"encoding/json"
	"strings"
	"testing"

	aif "github.com/fred66sp/agent-interaction-forms"

	"github.com/fred66sp/nan-opencode-delegation/runner-go/internal/store"
)

const prepareRequest = `{"aif":"0.2","operation":"deck_prepare","input":{
	"agent":"general","task":"tk-9","goal":"Actualizar los documentos",
	"scope":["docs/runner/PRD.md","docs/runner/DESIGN.md"],
	"checks":["grep de los ajustes","wc -l"],"criteria":"Los documentos reflejan el cambio."}}`

func prepareAIF(t *testing.T, s *store.Store) (string, string) {
	t.Helper()
	response, doc := exec(t, s, prepareRequest)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("prepare = %s", mustJSON(response))
	}
	outcome := doc["outcome"].(map[string]any)
	return outcome["id"].(string), outcome["fingerprint"].(string)
}

func TestDiscoveryListsTenOperations(t *testing.T) {
	response, doc := exec(t, newStore(t), `{"aif":"0.2"}`)
	if response.Discovery == nil {
		t.Fatalf("no es descubrimiento: %s", mustJSON(response))
	}
	operations := doc["operations"].([]any)
	if len(operations) != 10 {
		t.Fatalf("descubrimiento con %d operaciones, se esperan 10", len(operations))
	}
	wanted := []string{"deck_prepare", "deck_launch", "deck_return", "deck_close", "deck_note", "deck_list"}
	found := map[string]bool{}
	for _, entry := range operations {
		op := entry.(map[string]any)
		if strings.TrimSpace(op["description"].(string)) == "" {
			t.Fatalf("operación sin regla de uso: %v", op)
		}
		found[op["id"].(string)] = true
	}
	for _, id := range wanted {
		if !found[id] {
			t.Fatalf("el descubrimiento no lista %s: %v", id, found)
		}
	}
}

func TestDeckAIFCycle(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)

	response, doc := exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`","subagent_session":"ses_sub"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("launch = %s", mustJSON(response))
	}
	launch := doc["outcome"].(map[string]any)
	if launch["state"] != "launched" || launch["subagent_session"] != "ses_sub" {
		t.Fatalf("launch = %v", launch)
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"completed",
		"checks":[{"check":"grep de los ajustes","observed":"5 ajustes en 3/3 documentos"},
		{"check":"wc -l","observed":"DESIGN 149, PRD 78"}]}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("return = %s", mustJSON(response))
	}
	ret := doc["outcome"].(map[string]any)
	if len(ret["pendientes"].([]any)) != 0 || ret["returns"] != float64(1) {
		t.Fatalf("return = %v", ret)
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_close","input":{"id":"`+id+`","outcome":"done"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("close = %s", mustJSON(response))
	}
	if doc["outcome"].(map[string]any)["state"] != "closed" {
		t.Fatalf("close = %v", doc["outcome"])
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"all"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("list = %s", mustJSON(response))
	}
	if len(doc["outcome"].(map[string]any)["delegations"].([]any)) != 1 {
		t.Fatalf("list = %v", doc["outcome"])
	}
}

func TestDeckAIFReturnRejectionNamesThePartAndKeepsState(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)
	exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`"}}`)

	full := "RESULTADO-COMPLETO-123 con todos los detalles"
	request := `{"aif":"0.2","operation":"deck_return","input":{"id":"` + id + `","status":"partial",
		"checks":[{"check":"grep de los ajustes","observed":"` + full + `"},
		{"check":"wc -l","observed":"Se revisó el fichero y quedó listo."}]}}`
	response, _ := exec(t, s, request)
	if response.Result != aif.ResultInvalid {
		t.Fatalf("retorno con anáfora = %s", mustJSON(response))
	}
	if problem, ok := response.Invalid["checks"]; !ok ||
		!strings.Contains(problem.Reason, "checks[1]") || !strings.Contains(problem.Reason, "«el fichero»") {
		t.Fatalf("el rechazo no ubica la comprobación: %s", mustJSON(response))
	}
	raw := mustJSON(response)
	if strings.Contains(raw, full) || strings.Contains(raw, "quedó listo") {
		t.Fatalf("el rechazo expone el resultado observado: %s", raw)
	}

	_, doc := exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"all"}}`)
	delegations := doc["outcome"].(map[string]any)["delegations"].([]any)
	if len(delegations) != 1 || delegations[0].(map[string]any)["state"] != "launched" {
		t.Fatalf("el rechazo alteró el estado: %s", mustJSON(response))
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"completed",
		"checks":[{"check":"grep de los ajustes","observed":"5 ajustes en 3/3 documentos"},
		{"check":"wc -l","observed":"DESIGN 149, PRD 78"}]}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("retorno corregido = %s", mustJSON(response))
	}
	if doc["outcome"].(map[string]any)["returns"] != float64(1) {
		t.Fatalf("el rechazo dejó un retorno registrado: %s", mustJSON(response))
	}
}

// TestDeckAIFReturnRejectionNeverEchoesTheReturnedText fixes the shape of the
// reparable response: the rejection names the offending part with its path and
// the request values never appear in invalid nor collected.
func TestDeckAIFReturnRejectionNeverEchoesTheReturnedText(t *testing.T) {
	cases := []struct {
		name       string
		checks     []map[string]string
		risks      string
		wantField  string
		otherField string
		wantReason []string
		secrets    []string
	}{
		{
			name: "solo checks",
			checks: []map[string]string{
				{"check": "grep de los ajustes", "observed": "SECRETO-CHECK-111 4 de 5"},
				{"check": "wc -l", "observed": "Se revisó el fichero SECRETO-CHECK-AMB-111 y quedó listo."},
			},
			risks:      "SECRETO-RISKS-111 el límite no se probó",
			wantField:  "checks",
			otherField: "risks",
			wantReason: []string{"checks[1] línea 1", "«el fichero»"},
			secrets:    []string{"SECRETO-CHECK-111", "SECRETO-CHECK-AMB-111", "SECRETO-RISKS-111", "quedó listo"},
		},
		{
			name: "solo risks",
			checks: []map[string]string{
				{"check": "grep de los ajustes", "observed": "SECRETO-CHECK-222 4 de 5"},
				{"check": "wc -l", "observed": "149 líneas"},
			},
			risks:      "el fichero SECRETO-RISKS-222 sigue sin probar",
			wantField:  "risks",
			otherField: "checks",
			wantReason: []string{"risks línea 1", "«el fichero»"},
			secrets:    []string{"SECRETO-CHECK-222", "SECRETO-RISKS-222", "sigue sin probar"},
		},
		{
			name: "checks y risks",
			checks: []map[string]string{
				{"check": "grep de los ajustes", "observed": "SECRETO-CHECK-333 4 de 5"},
				{"check": "wc -l", "observed": "Se revisó el fichero SECRETO-CHECK-AMB-333 y quedó listo."},
			},
			risks:      "el fichero SECRETO-RISKS-333 sigue sin probar",
			wantField:  "checks",
			wantReason: []string{"checks[1] línea 1", "risks línea 1", "«el fichero»"},
			secrets:    []string{"SECRETO-CHECK-333", "SECRETO-CHECK-AMB-333", "SECRETO-RISKS-333", "quedó listo", "sigue sin probar"},
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore(t)
			id, _ := prepareAIF(t, s)
			exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`"}}`)

			request, err := json.Marshal(map[string]any{
				"aif": "0.2", "operation": "deck_return",
				"input": map[string]any{"id": id, "status": "partial", "checks": tt.checks, "risks": tt.risks},
			})
			if err != nil {
				t.Fatal(err)
			}
			response, _ := exec(t, s, string(request))
			if response.Result != aif.ResultInvalid {
				t.Fatalf("%s: resultado = %s", tt.name, mustJSON(response))
			}
			problem, ok := response.Invalid[tt.wantField]
			if !ok {
				t.Fatalf("%s: el rechazo no nombra %s: %s", tt.name, tt.wantField, mustJSON(response))
			}
			for _, want := range tt.wantReason {
				if !strings.Contains(problem.Reason, want) {
					t.Fatalf("%s: la razón no contiene %q: %q", tt.name, want, problem.Reason)
				}
			}
			if tt.otherField != "" {
				if _, echoed := response.Invalid[tt.otherField]; echoed {
					t.Fatalf("%s: el rechazo atribuye también a %s: %s", tt.name, tt.otherField, mustJSON(response))
				}
			}
			raw := mustJSON(response)
			for _, secret := range tt.secrets {
				if strings.Contains(raw, secret) {
					t.Fatalf("%s: la respuesta expone %q: %s", tt.name, secret, raw)
				}
			}
			for _, part := range []string{"checks", "risks"} {
				if value, echoed := response.Collected[part]; echoed {
					t.Fatalf("%s: collected devuelve %s: %s", tt.name, part, value)
				}
			}
			_, doc := exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"all"}}`)
			delegations := doc["outcome"].(map[string]any)["delegations"].([]any)
			if len(delegations) != 1 || delegations[0].(map[string]any)["state"] != "launched" {
				t.Fatalf("%s: el rechazo alteró el estado: %s", tt.name, mustJSON(response))
			}
		})
	}
}

func TestDeckAIFCompletedRejectionNeverEchoesTheFailedReason(t *testing.T) {
	s := newStore(t)
	response, doc := exec(t, s, `{"aif":"0.2","operation":"deck_prepare","input":{
		"agent":"general","goal":"Verificar el paquete","scope":["runner-go"],
		"checks":["go test ./..."],"criteria":"la suite pasa"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("prepare = %s", mustJSON(response))
	}
	id := doc["outcome"].(map[string]any)["id"].(string)
	exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`"}}`)

	const privado = "DATO-SINTETICO-PRIVADO"
	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"completed",
		"checks":[{"check":"go test ./...","failed":"`+privado+`"}]}}`)
	if response.Result != aif.ResultInvalid {
		t.Fatalf("completed con fallo = %s", mustJSON(response))
	}
	problem, ok := response.Invalid["checks"]
	if !ok || !strings.Contains(problem.Reason, "go test ./...") {
		t.Fatalf("el rechazo no identifica la comprobación: %s", mustJSON(response))
	}
	if strings.Contains(mustJSON(response), privado) {
		t.Fatalf("el rechazo expone el motivo del fallo: %s", mustJSON(response))
	}
	_, doc = exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"all"}}`)
	delegations := doc["outcome"].(map[string]any)["delegations"].([]any)
	if len(delegations) != 1 || delegations[0].(map[string]any)["state"] != "launched" {
		t.Fatalf("el rechazo alteró el estado: %s", mustJSON(response))
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"partial",
		"checks":[{"check":"go test ./...","failed":"`+privado+`"}]}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("partial = %s", mustJSON(response))
	}
	pendings := doc["outcome"].(map[string]any)["pendientes"].([]any)
	if len(pendings) != 1 || !strings.Contains(pendings[0].(string), privado) {
		t.Fatalf("el partial aceptado no conserva el motivo: %v", pendings)
	}

	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"completed",
		"checks":[]}}`)
	if response.Result != aif.ResultInvalid {
		t.Fatalf("completed con fallo retenido = %s", mustJSON(response))
	}
	if strings.Contains(mustJSON(response), privado) {
		t.Fatalf("el rechazo expone el fallo retenido: %s", mustJSON(response))
	}
	_, doc = exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"all"}}`)
	delegations = doc["outcome"].(map[string]any)["delegations"].([]any)
	if len(delegations) != 1 || delegations[0].(map[string]any)["state"] != "returned" {
		t.Fatalf("el rechazo alteró el estado retenido: %s", mustJSON(response))
	}

	response, doc = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"completed",
		"checks":[{"check":"go test ./...","observed":"ok"}]}}`)
	if response.Result != aif.ResultExecuted || doc["outcome"].(map[string]any)["returns"] != float64(2) {
		t.Fatalf("la recuperación = %s", mustJSON(response))
	}
}

func TestDeckAIFDuplicateIsDeniedWithTheExistingID(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)
	response, _ := exec(t, s, prepareRequest)
	if response.Result != aif.ResultDenied {
		t.Fatalf("duplicado = %s", mustJSON(response))
	}
	if !strings.Contains(response.Reason, "existing="+id) || !strings.Contains(response.Reason, "state=prepared") {
		t.Fatalf("denied sin el id existente: %q", response.Reason)
	}
}

func TestDeckAIFMissingAndUnknownMembers(t *testing.T) {
	s := newStore(t)
	response, doc := exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{}}`)
	if response.Result != aif.ResultInputNeeded || doc["missing"].([]any)[0] != "id" {
		t.Fatalf("falta id = %s", mustJSON(response))
	}
	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_prepare","input":{
		"agent":"general","goal":"objetivo","scope":[],"checks":[],"criteria":"hecho","extra":1}}`)
	if response.Result != aif.ResultInvalid || !strings.Contains(mustJSON(response), "miembro desconocido") {
		t.Fatalf("miembro desconocido = %s", mustJSON(response))
	}
	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"0123456789ab","status":"partial","status":"blocked","checks":[]}}`)
	if response.Result != aif.ResultMalformedRequest {
		t.Fatalf("claves duplicadas = %s", mustJSON(response))
	}
}

func TestDeckAIFCloseGuardAndObserved(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)
	exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`"}}`)

	response, _ := exec(t, s, `{"aif":"0.2","operation":"deck_close","input":{"id":"`+id+`","outcome":"superseded"}}`)
	if response.Result != aif.ResultDenied {
		t.Fatalf("cierre desde launched sin retorno = %s", mustJSON(response))
	}
	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_close","input":{"id":"`+id+`","outcome":"superseded",
		"observed":"el subagente no existe en OpenCode: la sesión terminó sin lanzarlo"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("cierre con observed = %s", mustJSON(response))
	}
}

func TestDeckAIFNotFoundAndWrongState(t *testing.T) {
	s := newStore(t)
	response, _ := exec(t, s, `{"aif":"0.2","operation":"deck_note","input":{"id":"ffffffffffff","text":"nota"}}`)
	if response.Result != aif.ResultFailed || response.Code != "E_NOT_FOUND" {
		t.Fatalf("id inexistente = %s", mustJSON(response))
	}
	id, _ := prepareAIF(t, s)
	response, _ = exec(t, s, `{"aif":"0.2","operation":"deck_return","input":{"id":"`+id+`","status":"partial",
		"checks":[{"check":"grep de los ajustes","failed":"no ejecutado"},{"check":"wc -l","failed":"no ejecutado"}]}}`)
	if response.Result != aif.ResultInvalid || !strings.Contains(mustJSON(response), "no está lanzado") {
		t.Fatalf("retorno desde prepared = %s", mustJSON(response))
	}
}

func TestDeckAIFOrphansAndPhaseWarnings(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)
	response, doc := exec(t, s, `{"aif":"0.2","operation":"deck_list","input":{"state":"orphans"}}`)
	if response.Result != aif.ResultExecuted || len(doc["outcome"].(map[string]any)["delegations"].([]any)) != 1 {
		t.Fatalf("orphans = %s", mustJSON(response))
	}
	response, doc = exec(t, s, `{"aif":"0.2","operation":"phase_next","input":{"evidence":"clasificado"}}`)
	if response.Result != aif.ResultExecuted {
		t.Fatalf("phase_next = %s", mustJSON(response))
	}
	warnings, _ := doc["outcome"].(map[string]any)["warnings"].([]any)
	joined := mustJSON(warnings)
	if !strings.Contains(joined, id) {
		t.Fatalf("la transición no avisa del encargo abierto: %s", mustJSON(response))
	}
}

func TestDeckAIFNoteKeepsState(t *testing.T) {
	s := newStore(t)
	id, _ := prepareAIF(t, s)
	exec(t, s, `{"aif":"0.2","operation":"deck_launch","input":{"id":"`+id+`"}}`)
	response, doc := exec(t, s, `{"aif":"0.2","operation":"deck_note","input":{"id":"`+id+`",
		"text":"el subagente sigue trabajando","observed":true,"subagent_session":"ses_sub"}}`)
	if response.Result != aif.ResultExecuted || doc["outcome"].(map[string]any)["state"] != "launched" {
		t.Fatalf("nota = %s", mustJSON(response))
	}
}
