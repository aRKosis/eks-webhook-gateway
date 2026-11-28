package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func review(t *testing.T, object string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"apiVersion": "admission.k8s.io/v1",
		"kind":       "AdmissionReview",
		"request": map[string]any{
			"uid":    "11111111-2222-3333-4444-555555555555",
			"kind":   map[string]string{"group": "", "version": "v1", "kind": "ConfigMap"},
			"object": json.RawMessage(object),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func do(t *testing.T, h http.Handler, method, path string, body []byte) (*httptest.ResponseRecorder, admissionReview) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.RemoteAddr = "10.251.0.2:51234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out admissionReview
	if rec.Code == http.StatusOK && strings.HasPrefix(path, "/") && path != "/healthz" {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("response is not an AdmissionReview: %v\n%s", err, rec.Body.String())
		}
	}
	return rec, out
}

func TestHealthz(t *testing.T) {
	rec, _ := do(t, newHandler("srv"), http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestMutateAddsAnnotation(t *testing.T) {
	tests := []struct {
		name      string
		object    string
		wantPatch string
	}{
		{
			name:      "no annotations map",
			object:    `{"metadata":{"name":"cm"}}`,
			wantPatch: `[{"op":"add","path":"/metadata/annotations","value":{"ewg.dev/mutated-by":"srv"}}]`,
		},
		{
			name:      "existing annotations",
			object:    `{"metadata":{"name":"cm","annotations":{"a":"b"}}}`,
			wantPatch: `[{"op":"add","path":"/metadata/annotations/ewg.dev~1mutated-by","value":"srv"}]`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, out := do(t, newHandler("srv"), http.MethodPost, "/mutate", review(t, tt.object))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			r := out.Response
			if r == nil || !r.Allowed || r.UID != "11111111-2222-3333-4444-555555555555" {
				t.Fatalf("bad response: %+v", r)
			}
			if r.PatchType == nil || *r.PatchType != "JSONPatch" {
				t.Fatalf("patchType = %v", r.PatchType)
			}
			if string(r.Patch) != tt.wantPatch {
				t.Fatalf("patch = %s\nwant    %s", r.Patch, tt.wantPatch)
			}
			if out.APIVersion != "admission.k8s.io/v1" || out.Kind != "AdmissionReview" {
				t.Fatalf("envelope = %s/%s", out.APIVersion, out.Kind)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	_, allow := do(t, newHandler("srv"), http.MethodPost, "/validate", review(t, `{"metadata":{"name":"cm"}}`))
	if !allow.Response.Allowed {
		t.Fatalf("expected allowed, got %+v", allow.Response)
	}
	_, deny := do(t, newHandler("srv"), http.MethodPost, "/validate",
		review(t, `{"metadata":{"name":"cm","labels":{"ewg.dev/deny":"true"}}}`))
	if deny.Response.Allowed {
		t.Fatal("expected denied")
	}
	if deny.Response.Result == nil || !strings.Contains(deny.Response.Result.Message, "denied by srv") {
		t.Fatalf("deny message = %+v", deny.Response.Result)
	}
}

// The warning is how a human sees *which source IP* reached the webhook:
// the control plane's IP directly, or the gateway pod's IP after masquerade.
func TestWarningReportsSourceAddress(t *testing.T) {
	for _, path := range []string{"/mutate", "/validate"} {
		_, out := do(t, newHandler("srv"), http.MethodPost, path, review(t, `{"metadata":{"name":"cm"}}`))
		if len(out.Response.Warnings) != 1 || !strings.Contains(out.Response.Warnings[0], "srv reached from 10.251.0.2") {
			t.Fatalf("%s warnings = %q", path, out.Response.Warnings)
		}
	}
}

func TestBadRequests(t *testing.T) {
	h := newHandler("srv")
	if rec, _ := do(t, h, http.MethodGet, "/mutate", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /mutate = %d", rec.Code)
	}
	if rec, _ := do(t, h, http.MethodPost, "/validate", []byte("{not json")); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed body = %d", rec.Code)
	}
	if rec, _ := do(t, h, http.MethodPost, "/validate", []byte(`{"kind":"AdmissionReview"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("missing request = %d", rec.Code)
	}
}
