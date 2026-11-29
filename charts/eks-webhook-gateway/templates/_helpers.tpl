{{- define "ewg.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "ewg.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "ewg.selectorLabels" -}}
app.kubernetes.io/name: {{ include "ewg.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "ewg.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{ include "ewg.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "ewg.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "ewg.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
.Values.affinity merged with the default affinities, keeping Kubernetes' meaning:
required node terms are OR-ed, so the hybrid exclusion joins every term.
*/}}
{{- define "ewg.affinity" -}}
{{- $affinity := deepCopy (.Values.affinity | default dict) }}
{{- if .Values.defaultAffinities.enabled }}
{{- $notHybrid := dict "key" "eks.amazonaws.com/compute-type" "operator" "NotIn" "values" (list "hybrid") }}
{{- $node := get $affinity "nodeAffinity" | default dict }}
{{- $required := get $node "requiredDuringSchedulingIgnoredDuringExecution" | default dict }}
{{- $terms := list }}
{{- range (get $required "nodeSelectorTerms" | default (list dict)) }}
{{- $terms = append $terms (set . "matchExpressions" (append (get . "matchExpressions" | default list) $notHybrid)) }}
{{- end }}
{{- $_ := set $required "nodeSelectorTerms" $terms }}
{{- $_ = set $node "requiredDuringSchedulingIgnoredDuringExecution" $required }}
{{- $_ = set $affinity "nodeAffinity" $node }}
{{- $onePerNode := dict "topologyKey" "kubernetes.io/hostname" "labelSelector" (dict "matchLabels" (include "ewg.selectorLabels" . | fromYaml)) }}
{{- $anti := get $affinity "podAntiAffinity" | default dict }}
{{- $_ = set $anti "requiredDuringSchedulingIgnoredDuringExecution" (append (get $anti "requiredDuringSchedulingIgnoredDuringExecution" | default list) $onePerNode) }}
{{- $_ = set $affinity "podAntiAffinity" $anti }}
{{- end }}
{{- with $affinity }}
{{- toYaml . }}
{{- end }}
{{- end }}

{{/* gwlbtun's configuration file: the set options and the health port, never the hooks. */}}
{{- define "ewg.gwlbtunConfig" -}}
{{- $out := dict "port" (toString .Values.ports.health) }}
{{- range $key, $value := omit .Values.gwlbtun.config "cmdnew" "cmddel" "interface" "port" }}
{{- if not (or (kindIs "invalid" $value) (and (kindIs "string" $value) (eq $value "")) (and (kindIs "slice" $value) (empty $value))) }}
{{- $_ := set $out $key $value }}
{{- end }}
{{- end }}
{{- toYaml $out }}
{{- end }}

{{- define "ewg.image" -}}
{{- with .Values.image.registry }}{{ . }}/{{ end }}{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}
{{- end }}
