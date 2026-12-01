package integrations

import "testing"

func TestRegistry(t *testing.T) {
	want := []string{"databricks", "snowflake", "redshift", "azuresql", "bigquery"}
	if len(All()) != len(want) {
		t.Fatalf("got %d", len(All()))
	}
	for i, k := range want {
		it := All()[i]
		if it.Key != k || it.Status != "stub" || len(it.Steps) == 0 || len(it.Snippets) == 0 || len(it.Fields) == 0 {
			t.Errorf("%s incomplete: %+v", k, it.Key)
		}
		for _, f := range it.Fields {
			if f.Secret && f.Example != "" {
				t.Errorf("%s.%s secret field has an example value", k, f.Key)
			}
		}
	}
	if ok, msg := TestConnection("snowflake"); ok || msg == "" {
		t.Fatal("stub should not claim success")
	}
}
