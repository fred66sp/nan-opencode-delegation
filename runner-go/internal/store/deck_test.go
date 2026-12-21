package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fred66sp/nan-opencode-delegation/runner-go/internal/ledger"
)

func samplePrepare() PrepareInput {
	return PrepareInput{
		Agent:    "general",
		Task:     "tk-1",
		Goal:     "Actualizar los tres documentos",
		Scope:    []string{"docs/runner/PRD.md", "docs/runner/DESIGN.md"},
		Checks:   []string{"grep de los ajustes", "wc -l"},
		Criteria: "Los documentos reflejan el cambio sin ampliar alcance.",
	}
}

func mustPrepare(t *testing.T, s *Store, in PrepareInput) (string, string) {
	t.Helper()
	raw, err := s.Prepare("ses_o", "", in)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	out := outcomeOf(t, raw)
	return out["id"].(string), out["fingerprint"].(string)
}

func mustLaunch(t *testing.T, s *Store, id string) {
	t.Helper()
	if _, err := s.Launch("ses_o", id, "", ""); err != nil {
		t.Fatalf("Launch: %v", err)
	}
}

func mustReturn(t *testing.T, s *Store, id, status, risks string, checks []ReturnCheck) map[string]any {
	t.Helper()
	raw, err := s.Return("ses_o", id, status, risks, "", checks)
	if err != nil {
		t.Fatalf("Return %s: %v", status, err)
	}
	return outcomeOf(t, raw)
}

// El modelo es metadato de ejecución: se registra y se proyecta, pero no entra
// en la huella, así que otro modelo no desbloquea un duplicado abierto.
func TestModelIsMetadataNotFingerprint(t *testing.T) {
	s := openTemp(t)
	first := "opencode-go/deepseek-v4.1-flash#high"
	in := samplePrepare()
	in.Model = first
	id, fingerprint := mustPrepare(t, s, in)
	in.Model = "sakana/fugu-max-v2"
	_, err := s.Prepare("ses_o", "", in)
	var dup *DuplicateError
	if !errors.As(err, &dup) || dup.ID != id {
		t.Fatalf("el modelo no debe cambiar la identidad del encargo: err = %v", err)
	}
	raw, err := s.ListProjection("all")
	if err != nil {
		t.Fatalf("ListProjection: %v", err)
	}
	var out struct {
		Delegations []ledger.Delegation `json:"delegations"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(out.Delegations) != 1 || out.Delegations[0].Model != first {
		t.Fatalf("modelo registrado = %+v", out.Delegations)
	}
	if out.Delegations[0].Fingerprint != fingerprint {
		t.Fatalf("huella = %s, esperada %s", out.Delegations[0].Fingerprint, fingerprint)
	}
	open, err := s.OpenDelegations(10)
	if err != nil {
		t.Fatalf("OpenDelegations: %v", err)
	}
	if len(open) != 1 || open[0].Model != first {
		t.Fatalf("OpenDelegations modelo = %+v", open)
	}
}

// Un ledger anterior a la columna model se abre sin perder filas y gana la
// columna vacía; la segunda apertura no repite el ALTER.
func TestModelColumnMigratesAnOldLedger(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".run", "orchestrator.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE delegations (
		id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, agent TEXT NOT NULL,
		task TEXT NOT NULL DEFAULT '', goal TEXT NOT NULL DEFAULT '', scope TEXT NOT NULL DEFAULT '[]',
		checks TEXT NOT NULL DEFAULT '[]', criteria TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL, outcome TEXT, prepared_phase INTEGER,
		orchestrator_session TEXT NOT NULL DEFAULT '', subagent_session TEXT NOT NULL DEFAULT '',
		observed TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO delegations(id, fingerprint, agent, state, created_at, updated_at)
		VALUES('x', 'f', 'general', 'prepared', 't', 't')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(root, true)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	var model string
	if err := s.db.QueryRow("SELECT model FROM delegations WHERE id = 'x'").Scan(&model); err != nil {
		t.Fatalf("model tras migrar: %v", err)
	}
	if model != "" {
		t.Fatalf("model = %q, esperado vacío", model)
	}
}

func TestDeckCycle(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)
	ret := mustReturn(t, s, id, "completed", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes en 3/3 documentos"},
		{Check: "wc -l", Observed: "DESIGN 149, PRD 78"},
	})
	if ret["state"] != ledger.StateReturned || len(ret["pendientes"].([]any)) != 0 {
		t.Fatalf("retorno = %v", ret)
	}
	raw, err := s.CloseDelegation("ses_o", id, "done", "", "", nil)
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	closeOut := outcomeOf(t, raw)
	if closeOut["state"] != ledger.StateClosed || closeOut["outcome"] != "done" ||
		len(closeOut["pendientes"].([]any)) != 0 {
		t.Fatalf("cierre = %v", closeOut)
	}
	var state, outcome string
	if err := s.db.QueryRow("SELECT state, COALESCE(outcome,'') FROM delegations WHERE id = ?", id).Scan(&state, &outcome); err != nil {
		t.Fatal(err)
	}
	var returns int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&returns); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateClosed || outcome != "done" || returns != 1 {
		t.Fatalf("fila final = %s/%s, retornos %d", state, outcome, returns)
	}
}

func TestDeckDuplicateOnlyWhileOpen(t *testing.T) {
	s := openTemp(t)
	id, fingerprint := mustPrepare(t, s, samplePrepare())
	_, err := s.Prepare("ses_o", "", samplePrepare())
	var duplicate *DuplicateError
	if !errors.As(err, &duplicate) {
		t.Fatalf("duplicado abierto = %v", err)
	}
	if duplicate.ID != id || duplicate.State != ledger.StatePrepared {
		t.Fatalf("duplicado = %+v, esperaba %s", duplicate, id)
	}

	mustLaunch(t, s, id)
	mustReturn(t, s, id, "completed", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Observed: "149 líneas"},
	})
	_, err = s.Prepare("ses_o", "", samplePrepare())
	if !errors.As(err, &duplicate) || duplicate.State != ledger.StateReturned {
		t.Fatalf("un retorno pendiente debía bloquear: %v", err)
	}
	_, err = s.Launch("ses_o", id, "", "")
	var field *FieldError
	if !errors.As(err, &field) {
		t.Fatalf("un retorno no puede lanzarse: %v", err)
	}
	if _, err := s.CloseDelegation("ses_o", id, "done", "", "", nil); err != nil {
		t.Fatal(err)
	}
	again, againFingerprint := mustPrepare(t, s, samplePrepare())
	if again == id {
		t.Fatalf("el re-encargo reutilizó el id %s", id)
	}
	if againFingerprint != fingerprint {
		t.Fatalf("huella distinta: %s vs %s", againFingerprint, fingerprint)
	}
}

func TestDeckCloseGuards(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)

	_, err := s.CloseDelegation("ses_o", id, "superseded", "", "", nil)
	var guard *GuardError
	if !errors.As(err, &guard) {
		t.Fatalf("cierre desde launched sin retorno = %v", err)
	}
	var state string
	if err := s.db.QueryRow("SELECT state FROM delegations WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateLaunched {
		t.Fatalf("el cierre denegado mutó el estado: %s", state)
	}
	_, err = s.CloseDelegation("ses_o", id, "superseded", "no existe", "", nil)
	var field *FieldError
	if !errors.As(err, &field) {
		t.Fatalf("contraste corto = %v", err)
	}
	raw, err := s.CloseDelegation("ses_o", id, "superseded",
		"el subagente no existe en OpenCode: la sesión terminó sin lanzarlo", "", nil)
	if err != nil {
		t.Fatalf("cierre con contraste = %v", err)
	}
	if out := outcomeOf(t, raw); out["state"] != ledger.StateClosed || out["outcome"] != "superseded" {
		t.Fatalf("cierre con contraste = %v", out)
	}

	id2, _ := mustPrepare(t, s, PrepareInput{Agent: "general", Goal: "Otro encargo", Scope: []string{},
		Checks: []string{"go test ./..."}, Criteria: "verde"})
	mustLaunch(t, s, id2)
	mustReturn(t, s, id2, "partial", "faltó un fichero", []ReturnCheck{{Check: "go test ./...", Failed: "no ejecutado"}})
	if _, err := s.CloseDelegation("ses_o", id2, "absorbed", "", "", nil); err != nil {
		t.Fatalf("cierre desde returned = %v", err)
	}
}

func TestDeckReturnRejectsShapeAndDerivesPendings(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)

	_, err := s.Return("ses_o", id, "completed", "", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
	})
	var field *FieldError
	if !errors.As(err, &field) {
		t.Fatalf("retorno sin la comprobación esperada = %v", err)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("un retorno inválido se registró: %d filas", count)
	}

	partial := mustReturn(t, s, id, "partial", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "2 de 3 documentos"},
		{Check: "wc -l", Failed: "no ejecutado: presupuesto agotado"},
	})
	pendings := partial["pendientes"].([]any)
	if len(pendings) != 1 || !strings.Contains(pendings[0].(string), "wc -l") {
		t.Fatalf("pendientes parciales = %v", pendings)
	}
	classes := partial["checks"].([]any)
	if len(classes) != 2 {
		t.Fatalf("clasificación = %v", classes)
	}
	if classes[0].(map[string]any)["state"] != CheckExecuted || classes[1].(map[string]any)["state"] != CheckFailed {
		t.Fatalf("clasificación = %v", classes)
	}

	corrected := mustReturn(t, s, id, "completed", "", []ReturnCheck{
		{Check: "wc -l", Observed: "DESIGN 149, PRD 78"},
	})
	if corrected["returns"] != float64(2) || len(corrected["pendientes"].([]any)) != 0 {
		t.Fatalf("corrección = %v", corrected)
	}
	rows, err := s.db.Query("SELECT status FROM delegation_returns WHERE delegation_id = ? ORDER BY id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var statuses []string
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, status)
	}
	if strings.Join(statuses, ",") != "partial,completed" {
		t.Fatalf("versiones conservadas = %v", statuses)
	}
}

func TestDeckReturnNamesTheOffendingPart(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)

	full := "RESULTADO-COMPLETO-123 con todos los detalles"
	_, err := s.Return("ses_o", id, "partial", "", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: full},
		{Check: "wc -l", Observed: "Se revisó el fichero y quedó listo."},
	})
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "checks" {
		t.Fatalf("rechazo de una comprobación = %v", err)
	}
	if !strings.Contains(field.Reason, "checks[1]") || !strings.Contains(field.Reason, "«el fichero»") {
		t.Fatalf("el rechazo no ubica la comprobación: %q", field.Reason)
	}
	if strings.Contains(field.Reason, full) || strings.Contains(field.Reason, "quedó listo") {
		t.Fatalf("el rechazo expone el resultado observado: %q", field.Reason)
	}

	_, err = s.Return("ses_o", id, "partial", "Se revisó el fichero y quedó listo.", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: full},
		{Check: "wc -l", Observed: "149 líneas"},
	})
	if !errors.As(err, &field) || field.Field != "risks" {
		t.Fatalf("rechazo de risks = %v", err)
	}
	if !strings.Contains(field.Reason, "risks línea 1") || strings.Contains(field.Reason, full) {
		t.Fatalf("el rechazo de risks no lo ubica o expone resultados: %q", field.Reason)
	}

	var state string
	if err := s.db.QueryRow("SELECT state FROM delegations WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	var returns int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&returns); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateLaunched || returns != 0 {
		t.Fatalf("el rechazo alteró el estado: %s con %d retornos", state, returns)
	}
}

func TestDeckReturnNamesBothPartsWithoutEchoing(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)

	_, err := s.Return("ses_o", id, "partial", "el fichero SECRETO-RISKS sigue sin probar", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "SECRETO-CHECK 4 de 5"},
		{Check: "wc -l", Observed: "Se revisó el fichero SECRETO-CHECK-AMB y quedó listo."},
	})
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "checks" {
		t.Fatalf("rechazo de ambas partes = %v", err)
	}
	for _, want := range []string{"checks[1] línea 1", "risks línea 1", "«el fichero»"} {
		if !strings.Contains(field.Reason, want) {
			t.Fatalf("la razón no contiene %q: %q", want, field.Reason)
		}
	}
	for _, secret := range []string{"SECRETO-CHECK", "SECRETO-RISKS", "quedó listo", "sigue sin probar"} {
		if strings.Contains(field.Reason, secret) {
			t.Fatalf("el rechazo expone %q: %q", secret, field.Reason)
		}
	}
	var state string
	if err := s.db.QueryRow("SELECT state FROM delegations WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	var returns int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&returns); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateLaunched || returns != 0 {
		t.Fatalf("el rechazo alteró el estado: %s con %d retornos", state, returns)
	}
	if ret := mustReturn(t, s, id, "completed", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Observed: "149 líneas"},
	}); ret["returns"] != float64(1) {
		t.Fatalf("el retorno válido posterior = %v", ret)
	}
}

func TestDeckReturnChecksAnaphoraLineByLine(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)

	_, err := s.Return("ses_o", id, "partial", "", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Observed: "docs/runner/PRD.md\nSe revisó el fichero y quedó listo."},
	})
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "checks" {
		t.Fatalf("anáfora tras una ruta en otra línea = %v", err)
	}
	if !strings.Contains(field.Reason, "checks[1] línea 2") || !strings.Contains(field.Reason, "«el fichero»") {
		t.Fatalf("el rechazo no ubica la línea: %q", field.Reason)
	}
	if strings.Contains(field.Reason, "quedó listo") {
		t.Fatalf("el rechazo expone el resultado observado: %q", field.Reason)
	}

	if _, err := s.Return("ses_o", id, "completed", "", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Observed: "docs/runner/PRD.md: se revisó el fichero y quedó listo."},
	}); err != nil {
		t.Fatalf("la ruta en la misma línea debía aceptarse: %v", err)
	}
}

func TestDeckCompletedWithPendingsIsInvalid(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)
	_, err := s.Return("ses_o", id, "completed", "", "", []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Failed: "no ejecutado"},
	})
	var field *FieldError
	if !errors.As(err, &field) || !strings.Contains(field.Reason, "completed") {
		t.Fatalf("completed con fallos = %v", err)
	}
}

func TestDeckCompletedRejectionWithFailureDoesNotEchoTheReason(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, PrepareInput{Agent: "general", Goal: "Verificar el paquete",
		Scope: []string{"runner-go"}, Checks: []string{"go test ./..."}, Criteria: "la suite pasa"})
	mustLaunch(t, s, id)

	const privado = "DATO-SINTETICO-PRIVADO"
	_, err := s.Return("ses_o", id, "completed", "", "", []ReturnCheck{
		{Check: "go test ./...", Failed: privado},
	})
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "checks" {
		t.Fatalf("completed con fallo = %v", err)
	}
	if !strings.Contains(field.Reason, "go test ./...") || !strings.Contains(field.Reason, "fall") {
		t.Fatalf("el rechazo no identifica la comprobación pendiente: %q", field.Reason)
	}
	if strings.Contains(field.Reason, privado) {
		t.Fatalf("el rechazo expone el motivo del fallo: %q", field.Reason)
	}
	var state string
	if err := s.db.QueryRow("SELECT state FROM delegations WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	var returns int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&returns); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateLaunched || returns != 0 {
		t.Fatalf("el rechazo alteró el estado: %s con %d retornos", state, returns)
	}
}

func TestDeckCompletedRejectionKeepsRetainedFailureAndRecovers(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, PrepareInput{Agent: "general", Goal: "Verificar el paquete",
		Scope: []string{"runner-go"}, Checks: []string{"go test ./..."}, Criteria: "la suite pasa"})
	mustLaunch(t, s, id)

	const privado = "FALLO-RETENIDO-PRIVADO"
	partial := mustReturn(t, s, id, "partial", "", []ReturnCheck{
		{Check: "go test ./...", Failed: privado},
	})
	pendings := partial["pendientes"].([]any)
	if len(pendings) != 1 || !strings.Contains(pendings[0].(string), privado) {
		t.Fatalf("el partial aceptado no conserva el motivo: %v", pendings)
	}
	classes := partial["checks"].([]any)
	if len(classes) != 1 || classes[0].(map[string]any)["state"] != CheckFailed ||
		classes[0].(map[string]any)["observed"] != privado {
		t.Fatalf("el partial aceptado no conserva la clasificación: %v", classes)
	}

	_, err := s.Return("ses_o", id, "completed", "", "", nil)
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "checks" {
		t.Fatalf("completed con fallo retenido = %v", err)
	}
	if !strings.Contains(field.Reason, "go test ./...") || strings.Contains(field.Reason, privado) {
		t.Fatalf("el rechazo no identifica sin ecoar el fallo retenido: %q", field.Reason)
	}
	var state string
	if err := s.db.QueryRow("SELECT state FROM delegations WHERE id = ?", id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	var returns int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&returns); err != nil {
		t.Fatal(err)
	}
	if state != ledger.StateReturned || returns != 1 {
		t.Fatalf("el rechazo alteró el estado retenido: %s con %d retornos", state, returns)
	}

	recovered := mustReturn(t, s, id, "completed", "", []ReturnCheck{
		{Check: "go test ./...", Observed: "ok"},
	})
	if recovered["returns"] != float64(2) || len(recovered["pendientes"].([]any)) != 0 {
		t.Fatalf("la recuperación = %v", recovered)
	}
}

func TestDeckLaunchAndReturnIdempotent(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	first, err := s.Launch("ses_o", id, "ses_sub", "req-launch")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Launch("ses_o", id, "ses_sub", "req-launch")
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("lanzamiento repetido distinto:\n%s\n%s", first, second)
	}

	checks := []ReturnCheck{
		{Check: "grep de los ajustes", Observed: "5 ajustes"},
		{Check: "wc -l", Observed: "149 líneas"},
	}
	first, err = s.Return("ses_o", id, "completed", "", "req-return", checks)
	if err != nil {
		t.Fatal(err)
	}
	second, err = s.Return("ses_o", id, "completed", "", "req-return", checks)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("retorno repetido distinto:\n%s\n%s", first, second)
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM delegation_returns WHERE delegation_id = ?", id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("el reintento con request_id duplicó el retorno: %d", count)
	}

	again := mustReturn(t, s, id, "completed", "", checks)
	if again["returns"] != float64(2) {
		t.Fatalf("sin request_id, la corrección debía ser v2: %v", again)
	}
}

func TestDeckNoteNeverChangesState(t *testing.T) {
	s := openTemp(t)
	id, _ := mustPrepare(t, s, samplePrepare())
	mustLaunch(t, s, id)
	raw, err := s.Note("ses_o", id, "el subagente sigue trabajando", "ses_sub", "", true)
	if err != nil {
		t.Fatalf("Note: %v", err)
	}
	if out := outcomeOf(t, raw); out["state"] != ledger.StateLaunched {
		t.Fatalf("la nota cambió el estado: %v", out)
	}
	var subagent, state string
	if err := s.db.QueryRow("SELECT subagent_session, state FROM delegations WHERE id = ?", id).Scan(&subagent, &state); err != nil {
		t.Fatal(err)
	}
	if subagent != "ses_sub" || state != ledger.StateLaunched {
		t.Fatalf("nota = subagente %q, estado %q", subagent, state)
	}
	var observed string
	if err := s.db.QueryRow("SELECT observed FROM delegation_notes WHERE delegation_id = ?", id).Scan(&observed); err != nil {
		t.Fatal(err)
	}
	if observed != "1" {
		t.Fatalf("observed de la nota = %q", observed)
	}
	_, err = s.Note("ses_o", id, "otra identidad", "ses_otro", "", false)
	var field *FieldError
	if !errors.As(err, &field) {
		t.Fatalf("identidad distinta = %v", err)
	}
}

func TestDeckListProjection(t *testing.T) {
	s := openTemp(t)
	orphan, _ := mustPrepare(t, s, samplePrepare())
	launched, _ := mustPrepare(t, s, PrepareInput{Agent: "docs", Goal: "Otro encargo",
		Scope: []string{"docs"}, Checks: []string{"grep"}, Criteria: "hecho"})
	mustLaunch(t, s, launched)

	list := func(filter string) []any {
		raw, err := s.ListProjection(filter)
		if err != nil {
			t.Fatalf("List %s: %v", filter, err)
		}
		return outcomeOf(t, raw)["delegations"].([]any)
	}
	if got := list("orphans"); len(got) != 1 || got[0].(map[string]any)["id"] != orphan {
		t.Fatalf("orphans = %v", got)
	}
	if got := list("open"); len(got) != 2 {
		t.Fatalf("open = %v", got)
	}
	mustReturn(t, s, launched, "partial", "pendiente", []ReturnCheck{{Check: "grep", Failed: "no ejecutado"}})
	if _, err := s.CloseDelegation("ses_o", launched, "superseded", "", "", nil); err != nil {
		t.Fatal(err)
	}
	if got := list("orphans"); len(got) != 1 {
		t.Fatalf("orphans tras cierre = %v", got)
	}
	if got := list("open"); len(got) != 1 {
		t.Fatalf("open tras cierre = %v", got)
	}
	if got := list("all"); len(got) != 2 {
		t.Fatalf("all = %v", got)
	}
}

func TestDeckListWithoutDatabaseCreatesNothing(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	raw, err := s.ListProjection("all")
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomeOf(t, raw)["delegations"].([]any)) != 0 {
		t.Fatalf("proyección sin base = %s", raw)
	}
	if _, err := os.Stat(filepath.Join(root, ".run")); !os.IsNotExist(err) {
		t.Fatalf(".run se creó en una consulta: %v", err)
	}
}
