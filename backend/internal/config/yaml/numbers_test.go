package yaml

import (
	"encoding/json"
	"strings"
	"testing"
)

// Values from a JSON request body are float64; whole numbers must still be
// written as integers, never as 1.048576e+07.
func TestWholeNumbersFromJSONAreWrittenAsIntegers(t *testing.T) {
	var spec map[string]any
	if err := json.Unmarshal([]byte(`{"buffering":{"maxRequestBodyBytes":10485760,"memRequestBodyBytes":2097152,"retryExpression":"IsNetworkError() && Attempts() < 2"},"ratio":0.5,"list":[100000000,3]}`), &spec); err != nil {
		t.Fatal(err)
	}
	doc := mustParse(t, "http:\n  routers: {}\n")
	if err := SetNestedValue(doc, spec, "http", "middlewares", "limit"); err != nil {
		t.Fatal(err)
	}
	out, err := RenderYAML(doc)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{"maxRequestBodyBytes: 10485760", "memRequestBodyBytes: 2097152", "ratio: 0.5", "- 100000000", "- 3"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "e+0") || strings.Contains(got, "!!int") {
		t.Errorf("exponent form in:\n%s", got)
	}
}
