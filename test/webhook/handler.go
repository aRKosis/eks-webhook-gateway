package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
)

// Minimal admission.k8s.io/v1 types: enough for this test server, no k8s.io deps.
type admissionReview struct {
	APIVersion string             `json:"apiVersion"`
	Kind       string             `json:"kind"`
	Request    *admissionRequest  `json:"request,omitempty"`
	Response   *admissionResponse `json:"response,omitempty"`
}

type admissionRequest struct {
	UID    string          `json:"uid"`
	Object json.RawMessage `json:"object"`
}

type admissionResponse struct {
	UID       string  `json:"uid"`
	Allowed   bool    `json:"allowed"`
	Result    *status `json:"status,omitempty"`
	PatchType *string `json:"patchType,omitempty"`
	// Patch is the JSON patch; encoding/json base64-encodes []byte, as the API expects.
	Patch    []byte   `json:"patch,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

type status struct {
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

type objectMeta struct {
	Metadata struct {
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
}

const (
	annotationMutatedBy = "ewg.dev/mutated-by"
	labelDeny           = "ewg.dev/deny"
	maxBody             = 1 << 20
)

// newHandler returns the webhook mux. name identifies this server in patches,
// deny messages and warnings (e.g. "podnet/<pod-name>").
func newHandler(name string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("/mutate", admit(name, mutate))
	mux.HandleFunc("/validate", admit(name, validate))
	return mux
}

type admitFunc func(name string, obj objectMeta) (*admissionResponse, error)

func admit(name string, f admitFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var in admissionReview
		if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&in); err != nil {
			http.Error(w, "decode AdmissionReview: "+err.Error(), http.StatusBadRequest)
			return
		}
		if in.Request == nil {
			http.Error(w, "AdmissionReview has no request", http.StatusBadRequest)
			return
		}
		var obj objectMeta
		if len(in.Request.Object) > 0 {
			if err := json.Unmarshal(in.Request.Object, &obj); err != nil {
				http.Error(w, "decode object: "+err.Error(), http.StatusBadRequest)
				return
			}
		}
		resp, err := f(name, obj)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		src := remoteIP(r.RemoteAddr)
		resp.UID = in.Request.UID
		resp.Warnings = append(resp.Warnings, fmt.Sprintf("ewg-test-webhook %s reached from %s", name, src))
		slog.Info("admission", "path", r.URL.Path, "uid", resp.UID, "allowed", resp.Allowed, "remote", src)

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(admissionReview{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
			Response:   resp,
		})
	}
}

func mutate(name string, obj objectMeta) (*admissionResponse, error) {
	var op map[string]any
	if obj.Metadata.Annotations == nil {
		op = map[string]any{"op": "add", "path": "/metadata/annotations", "value": map[string]string{annotationMutatedBy: name}}
	} else {
		op = map[string]any{"op": "add", "path": "/metadata/annotations/" + jsonPointerEscape(annotationMutatedBy), "value": name}
	}
	patch, err := json.Marshal([]map[string]any{op})
	if err != nil {
		return nil, err
	}
	pt := "JSONPatch"
	return &admissionResponse{Allowed: true, PatchType: &pt, Patch: patch}, nil
}

func validate(name string, obj objectMeta) (*admissionResponse, error) {
	if obj.Metadata.Labels[labelDeny] == "true" {
		return &admissionResponse{
			Allowed: false,
			Result:  &status{Code: http.StatusForbidden, Message: fmt.Sprintf("denied by %s (label %s=true)", name, labelDeny)},
		}, nil
	}
	return &admissionResponse{Allowed: true}, nil
}

// jsonPointerEscape escapes a JSON Pointer (RFC 6901) reference token.
func jsonPointerEscape(s string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(s)
}

func remoteIP(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}
