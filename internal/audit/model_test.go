package audit

import (
	"errors"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

func validLog() AuditLog {
	id := 1
	return AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &id,
		SubjectType: SubjectStaff,
		SubjectID:   &id,
		Action:      Action{"example_action"},
		Entity:      Staff,
		EntityID:    &id,
	}
}

func TestValidateAcceptsCompleteLog(t *testing.T) {
	log := validLog()
	if err := log.Validate(); err != nil {
		t.Fatalf("expected valid log, got %v", err)
	}
}

func TestValidateRequiresAllMandatoryFields(t *testing.T) {
	cases := map[string]func(*AuditLog){
		"actor type":   func(l *AuditLog) { l.ActorType = domain.ActorType{} },
		"subject type": func(l *AuditLog) { l.SubjectType = SubjectType{} },
		"action":       func(l *AuditLog) { l.Action = Action{} },
		"entity":       func(l *AuditLog) { l.Entity = Entity{} },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			log := validLog()
			mutate(&log)
			if err := log.Validate(); !errors.Is(err, ErrInvalidAuditLog) {
				t.Fatalf("expected ErrInvalidAuditLog, got %v", err)
			}
		})
	}
}

func TestValidateRequiresActorIDForNonSystemActors(t *testing.T) {
	log := validLog()
	log.ActorID = nil
	if err := log.Validate(); !errors.Is(err, ErrInvalidAuditLog) {
		t.Fatalf("expected ErrInvalidAuditLog, got %v", err)
	}

	log.ActorType = domain.ActorTypeSystem
	if err := log.Validate(); err != nil {
		t.Fatalf("system actor without ID should be valid, got %v", err)
	}
}

func TestSanitizeMetadataRedactsSecrets(t *testing.T) {
	in := Metadata{
		"password":      "hunter2",
		"Refresh_Token": "abc",
		"jwt_secret":    "s",
		"authorization": "Bearer x",
		"cookie":        "a=b",
		"nested":        map[string]any{"access_token": "t", "ok": 1},
		"field":         "full_name",
	}

	out := SanitizeMetadata(in)

	for _, key := range []string{"password", "Refresh_Token", "jwt_secret", "authorization", "cookie"} {
		if out[key] != RedactedValue {
			t.Errorf("expected %q to be redacted, got %v", key, out[key])
		}
	}
	nested, ok := out["nested"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested map, got %T", out["nested"])
	}
	if nested["access_token"] != RedactedValue {
		t.Errorf("expected nested access_token to be redacted, got %v", nested["access_token"])
	}
	if nested["ok"] != 1 {
		t.Errorf("expected nested ok to be preserved, got %v", nested["ok"])
	}
	if out["field"] != "full_name" {
		t.Errorf("expected non-secret value to be preserved, got %v", out["field"])
	}
	if in["password"] != "hunter2" {
		t.Error("SanitizeMetadata must not mutate its input")
	}
}

func TestEnumScan(t *testing.T) {
	var a Action
	if err := a.Scan([]byte("x")); err != nil || a.String() != "x" {
		t.Fatalf("unexpected scan result %q, %v", a.String(), err)
	}
	if err := a.Scan(42); err == nil {
		t.Fatal("expected error scanning unsupported type")
	}
}
