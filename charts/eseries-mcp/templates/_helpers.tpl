{{/*
Expand the name of the chart.
*/}}
{{- define "eseries-mcp.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "eseries-mcp.fullname" -}}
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

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "eseries-mcp.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "eseries-mcp.labels" -}}
helm.sh/chart: {{ include "eseries-mcp.chart" . }}
{{ include "eseries-mcp.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "eseries-mcp.selectorLabels" -}}
app.kubernetes.io/name: {{ include "eseries-mcp.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "eseries-mcp.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "eseries-mcp.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Name of the Secret that carries eseries.yaml -- the caller-supplied
existingSecret, the name ESO's ExternalSecret creates, or the one this
chart creates itself, in that order of precedence.
*/}}
{{- define "eseries-mcp.configSecretName" -}}
{{- if .Values.eseriesConfig.existingSecret }}
{{- .Values.eseriesConfig.existingSecret }}
{{- else if .Values.externalSecret.enabled }}
{{- default (printf "%s-config" (include "eseries-mcp.fullname" .)) .Values.externalSecret.target.name }}
{{- else }}
{{- printf "%s-config" (include "eseries-mcp.fullname" .) }}
{{- end }}
{{- end }}

{{/*
Inspect only the config this chart actually renders. An existing Secret or an
ExternalSecret is opaque; its authentication and TLS must be set by the operator.
*/}}
{{- define "eseries-mcp.inlineConfig" -}}
{{- if or .Values.eseriesConfig.existingSecret .Values.externalSecret.enabled }}
{{- toJson (dict) }}
{{- else }}
{{- toJson .Values.eseriesConfig.data }}
{{- end }}
{{- end }}

{{- define "eseries-mcp.validate" -}}
{{- if not (kindIs "bool" .Values.allowWrites) }}
{{- fail "allowWrites must be a boolean" }}
{{- end }}
{{- range .Values.extraArgs }}
{{- $arg := toString . }}
{{- if and (regexMatch "^--(no-)?read-only(=|$)" $arg) (not (has $arg (list "--read-only" "--read-only=true"))) }}
{{- fail "extraArgs cannot disable --read-only; set allowWrites: true to opt in to write tools" }}
{{- end }}
{{- end }}
{{- $cfg := include "eseries-mcp.inlineConfig" . | fromJson }}
{{- $exposedWrites := and .Values.allowWrites (not .Values.eseriesConfig.existingSecret) (not .Values.externalSecret.enabled) (or .Values.ingress.enabled .Values.httpRoute.enabled (has .Values.service.type (list "NodePort" "LoadBalancer"))) }}
{{- range $name, $_ := $cfg }}
{{- if or (and (eq (lower $name) "mcpauth") (ne $name "McpAuth")) (and (eq (lower $name) "tls") (ne $name "Tls")) }}
{{- fail "eseriesConfig.data uses case-sensitive keys: use McpAuth for OAuth and Tls for native HTTPS" }}
{{- end }}
{{- end }}
{{- if ne $cfg.McpAuth nil }}
{{- if not (kindIs "map" $cfg.McpAuth) }}
{{- fail "eseriesConfig.data.McpAuth must be a map" }}
{{- end }}
{{- $issuer := trim (toString (default "" $cfg.McpAuth.issuer)) }}
{{- if or (empty $issuer) (empty (trim (toString (default "" $cfg.McpAuth.audience)))) }}
{{- fail "eseriesConfig.data.McpAuth requires both issuer and audience" }}
{{- end }}
{{- if and $exposedWrites (not (hasPrefix "https://" $issuer)) }}
{{- fail "eseriesConfig.data.McpAuth.issuer must use HTTPS for write-enabled network exposure" }}
{{- end }}
{{- else if $exposedWrites }}
{{- fail "write-enabled network exposure with inline configuration requires eseriesConfig.data.McpAuth; also configure client-facing HTTPS" }}
{{- end }}
{{- if ne $cfg.Tls nil }}
{{- if not (kindIs "map" $cfg.Tls) }}
{{- fail "eseriesConfig.data.Tls must be a map" }}
{{- end }}
{{- if or (empty (trim (toString (default "" $cfg.Tls.cert_file)))) (empty (trim (toString (default "" $cfg.Tls.key_file)))) }}
{{- fail "eseriesConfig.data.Tls requires both cert_file and key_file" }}
{{- end }}
{{- end }}
{{- if and .Values.listenerSet.enabled (not .Values.listenerSet.tlsSecretName) }}
{{- fail "listenerSet.tlsSecretName is required for the HTTPS listener" }}
{{- end }}
{{- end }}

{{- define "eseries-mcp.renderProbe" -}}
{{- $probe := deepCopy .probe }}
{{- if and .nativeTLS $probe.httpGet }}
{{- if and $probe.httpGet.scheme (ne $probe.httpGet.scheme "HTTPS") }}
{{- fail "HTTP health probes are incompatible with eseriesConfig.data.Tls; set httpGet.scheme to HTTPS or omit it" }}
{{- end }}
{{- $_ := set $probe.httpGet "scheme" "HTTPS" }}
{{- end }}
{{- toYaml $probe }}
{{- end }}

{{- define "eseries-mcp.nativeTLS" -}}
{{- $cfg := include "eseries-mcp.inlineConfig" . | fromJson }}
{{- if or (ne $cfg.Tls nil) (eq (dig "httpGet" "scheme" "" (.Values.livenessProbe | default dict)) "HTTPS") (eq (dig "httpGet" "scheme" "" (.Values.readinessProbe | default dict)) "HTTPS") -}}
true
{{- end -}}
{{- end }}
