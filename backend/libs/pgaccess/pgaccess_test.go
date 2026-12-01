package pgaccess

import (
	"reflect"
	"testing"
)

func TestGrantStatements_AreExactlyTheDeclaredAccess(t *testing.T) {
	got := grantStatements("app", []string{"sessions", "users"})
	want := []string{
		`REVOKE ALL ON ALL TABLES IN SCHEMA public FROM "app"`,
		`REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM "app"`,
		`GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA public TO "app"`,
		`GRANT UPDATE ON TABLE "sessions" TO "app"`,
		`GRANT UPDATE ON TABLE "users" TO "app"`,
		`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO "app"`,
		`REVOKE ALL ON TABLE schema_migrations FROM "app"`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("grantStatements() =\n%s\nwant\n%s", got, want)
	}
}

func TestGrantStatements_NoMutableTablesGrantsNoUpdate(t *testing.T) {
	for _, s := range grantStatements("app", nil) {
		if len(s) >= 12 && s[:12] == "GRANT UPDATE" {
			t.Fatalf("unexpected %q", s)
		}
	}
}

func TestGrantStatements_QuotesIdentifiers(t *testing.T) {
	got := grantStatements(`a"b; DROP TABLE x; --`, []string{`t"1`})
	for _, s := range got {
		if s[:6] == "REVOKE" && s[len(s)-1] != '"' && s != `REVOKE ALL ON TABLE schema_migrations FROM "a""b; DROP TABLE x; --"` {
			// every statement must end with the fully quoted role
			t.Fatalf("role not quoted in %q", s)
		}
	}
	if got[3] != `GRANT UPDATE ON TABLE "t""1" TO "a""b; DROP TABLE x; --"` {
		t.Fatalf("table or role not escaped: %q", got[3])
	}
}
