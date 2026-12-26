{{/* The name of everything the chart makes: that of the release, with the chart's when it is not in it. */}}
{{- define "dcimsum.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 52 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- /* 52, as the pod, its hash and its claim get names that are longer than this one and end at 63. */ -}}
{{- .Release.Name | trunc 52 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 52 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "dcimsum.selectorLabels" -}}
app.kubernetes.io/name: {{ default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "dcimsum.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "dcimsum.selectorLabels" . }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | trunc 63 | trimSuffix "-" | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "dcimsum.image" -}}
{{- if .Values.image.digest -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- else -}}
{{- printf "%s:%s" .Values.image.repository (.Values.image.tag | default .Chart.AppVersion) -}}
{{- end -}}
{{- end -}}

{{- define "dcimsum.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "dcimsum.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{/* The address people open: the one that is set, or the first host of the Ingress. */}}
{{- define "dcimsum.publicUrl" -}}
{{- if .Values.publicUrl -}}
{{- .Values.publicUrl -}}
{{- else if and .Values.ingress.enabled .Values.ingress.hosts -}}
{{- printf "%s://%s" (ternary "https" "http" (not (empty .Values.ingress.tls))) (first .Values.ingress.hosts) -}}
{{- end -}}
{{- end -}}

{{/* The path of that address, which is / for a name that dcimsum has for itself. */}}
{{- define "dcimsum.basePath" -}}
{{- $path := "" -}}
{{- with .Values.publicUrl -}}{{- $path = (urlParse .).path | trimSuffix "/" -}}{{- end -}}
{{- default "/" $path -}}
{{- end -}}

{{/* The Secret with the key for the stored passwords; nothing when dcimsum makes its own. */}}
{{- define "dcimsum.secretKeyName" -}}
{{- if .Values.secretKey.existingSecret -}}
{{- .Values.secretKey.existingSecret -}}
{{- else if .Values.secretKey.value -}}
{{- include "dcimsum.fullname" . -}}
{{- end -}}
{{- end -}}

{{/* The name of the CloudNativePG cluster, which the operator takes up to 50 letters of. */}}
{{- define "dcimsum.clusterName" -}}
{{- printf "%s-db" (include "dcimsum.fullname" . | trunc 47 | trimSuffix "-") -}}
{{- end -}}

{{/* The Secret with the address of the database; nothing when the data is in the volume. */}}
{{- define "dcimsum.databaseName" -}}
{{- if .Values.database.cloudnativepg.enabled -}}
{{- /* The operator makes it, with the user that owns the database. */ -}}
{{- printf "%s-app" (include "dcimsum.clusterName" .) -}}
{{- else if .Values.database.existingSecret -}}
{{- .Values.database.existingSecret -}}
{{- else if .Values.database.value -}}
{{- include "dcimsum.fullname" . -}}
{{- end -}}
{{- end -}}

{{/* The key in that Secret. */}}
{{- define "dcimsum.databaseKey" -}}
{{- if .Values.database.cloudnativepg.enabled }}uri{{ else }}{{ .Values.database.key }}{{ end -}}
{{- end -}}

{{/* The Secret with the token of the gateway. */}}
{{- define "dcimsum.tokenName" -}}
{{- ((.Values.gateway).token).existingSecret | default (include "dcimsum.fullname" .) -}}
{{- end -}}

{{/* The token as it is in the values, without the end of the line that --set-file has from a file. */}}
{{- define "dcimsum.tokenValue" -}}
{{- (((.Values.gateway).token).value | default "") | trim -}}
{{- end -}}

{{/* Whether there are several servers, or several programs of one gateway. */}}
{{- define "dcimsum.several" -}}
{{- if gt (int .Values.replicas) 1 }}true{{ end -}}
{{- end -}}

{{/* What a gateway is started with. */}}
{{- define "dcimsum.gatewayArgs" -}}
- gateway
- {{ printf "--server=%s" (.Values.gateway).server | quote }}
{{- if (.Values.gateway).insecure }}
- --insecure
{{- end }}
{{- range (.Values.gateway).allow }}
- {{ printf "--allow=%s" . | quote }}
{{- end }}
{{- if ((.Values.gateway).ca).existingConfigMap }}
- {{ printf "--ca-file=/server-ca/%s" ((.Values.gateway).ca).key | quote }}
{{- end }}
{{- end -}}

{{/* A gateway is started without the server and all that belongs to it. A value that is for those would do
     nothing, and is refused as one that is not known. */}}
{{- define "dcimsum.checkGateway" -}}
{{- $v := .Values -}}
{{- $server := dict
  "publicUrl" $v.publicUrl
  "trustedProxies" $v.trustedProxies
  "secretKey.existingSecret" $v.secretKey.existingSecret
  "secretKey.value" $v.secretKey.value
  "database.existingSecret" $v.database.existingSecret
  "database.value" $v.database.value
  "database.cloudnativepg.enabled" $v.database.cloudnativepg.enabled
  "service.type" (ne $v.service.type "ClusterIP")
  "service.nodePort" $v.service.nodePort
  "service.annotations" $v.service.annotations
  "ingress.enabled" $v.ingress.enabled
  "httpRoute.enabled" $v.httpRoute.enabled
  "serviceMonitor.enabled" $v.serviceMonitor.enabled
  "prometheusRule.enabled" $v.prometheusRule.enabled
  "grafanaDashboard.enabled" $v.grafanaDashboard.enabled
  "networkPolicy.from" $v.networkPolicy.from
-}}
{{- range $name, $set := $server -}}
{{- if $set -}}
{{- fail (printf "gateway.enabled makes this release a gateway and no server, and %s is for the server: leave it out, and give the server a release of its own" $name) -}}
{{- end -}}
{{- end -}}
{{- /* 10Gi is what the size is when nobody sets it. */ -}}
{{- range $name, $set := dict "existingClaim" $v.persistence.existingClaim "storageClass" $v.persistence.storageClass "annotations" $v.persistence.annotations "size" (ne (toString $v.persistence.size) "10Gi") -}}
{{- if $set -}}
{{- fail (printf "persistence.%s is for the volume of the server: that of a gateway is in gateway.persistence" $name) -}}
{{- end -}}
{{- end -}}
{{- if not $v.gateway.server -}}
{{- fail "gateway.enabled needs the address that people open dcimsum at in gateway.server, such as https://dcim.example.com" -}}
{{- end -}}
{{- if and (contains "http://" $v.gateway.server) (not $v.gateway.insecure) -}}
{{- fail "gateway.server is at http://, where whoever is on the way reads the token: give the https:// address, or gateway.insecure for a network where nobody else is" -}}
{{- end -}}
{{- if not (or $v.gateway.token.existingSecret $v.gateway.token.value) -}}
{{- fail "gateway.enabled needs the token that dcimsum made for the gateway: name its Secret in gateway.token.existingSecret, or give it in gateway.token.value" -}}
{{- end -}}
{{- /* The gateway would refuse it at its start. Without the text, which may be the token with a letter missing. */ -}}
{{- if and $v.gateway.token.value (not $v.gateway.token.existingSecret) (not (regexMatch "^dcg_[^_]{10}_.{43}$" (include "dcimsum.tokenValue" .))) -}}
{{- fail "gateway.token.value is not the whole token of a gateway, which begins with dcg_" -}}
{{- end -}}
{{- if gt (int $v.replicas) 8 -}}
{{- fail "replicas is more than 8, and the server has no more than 8 connected as one gateway" -}}
{{- end -}}
{{- end -}}

{{/* What cannot work together is said before anything is changed. */}}
{{- define "dcimsum.check" -}}
{{- if (.Values.gateway).enabled -}}
{{- include "dcimsum.checkGateway" . -}}
{{- else -}}
{{- if or (.Values.gateway).server (.Values.gateway).allow ((.Values.gateway).token).existingSecret ((.Values.gateway).token).value -}}
{{- fail "there are values of a gateway, and gateway.enabled is false: with it this release is that gateway, and without it another server" -}}
{{- end -}}
{{- $database := include "dcimsum.databaseName" . -}}
{{- $key := include "dcimsum.secretKeyName" . -}}
{{- if and .Values.database.cloudnativepg.enabled (or .Values.database.existingSecret .Values.database.value) -}}
{{- fail "database.cloudnativepg.enabled makes a database, and database.existingSecret or database.value names another: use one of them" -}}
{{- end -}}
{{- if and (include "dcimsum.several" .) (not $database) -}}
{{- fail "replicas is more than 1, and the data is in the volume of one pod: name a database on a server in database.existingSecret or database.value, or have one made with database.cloudnativepg.enabled" -}}
{{- end -}}
{{- if and (include "dcimsum.several" .) (not $key) -}}
{{- fail "replicas is more than 1, and each would make a key of its own for the stored passwords: give them one in secretKey.existingSecret or secretKey.value" -}}
{{- end -}}
{{- if and (include "dcimsum.several" .) .Values.persistence.enabled .Values.persistence.existingClaim -}}
{{- fail "replicas is more than 1, and persistence.existingClaim is the volume of one: leave it empty, and each gets its own" -}}
{{- end -}}
{{- if and $database (not .Values.persistence.enabled) (not $key) -}}
{{- fail "persistence.enabled is false, so the key for the passwords in the database would go with the pod: give one in secretKey.existingSecret or secretKey.value" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* What the values say to the server, or to the gateway, for which those of the server are empty. */}}
{{- define "dcimsum.env" -}}
{{- with include "dcimsum.publicUrl" . }}
- name: DCIMSUM_PUBLIC_URL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.trustedProxies }}
- name: DCIMSUM_TRUSTED_PROXIES
  value: {{ join "," . | quote }}
{{- end }}
{{- with .Values.timeZone }}
- name: TZ
  value: {{ . | quote }}
{{- end }}
{{- with include "dcimsum.secretKeyName" . }}
- name: DCIMSUM_SECRET_KEY
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ $.Values.secretKey.key }}
{{- end }}
{{- with include "dcimsum.databaseName" . }}
- name: DCIMSUM_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ . }}
      key: {{ include "dcimsum.databaseKey" $ }}
{{- end }}
{{- if (.Values.gateway).enabled }}
- name: DCIMSUM_GATEWAY_TOKEN
  valueFrom:
    secretKeyRef:
      name: {{ include "dcimsum.tokenName" . }}
      key: {{ ((.Values.gateway).token).key }}
{{- end }}
{{- with .Values.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}
