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

{{/* Whether servers stand by. */}}
{{- define "dcimsum.several" -}}
{{- if gt (int .Values.replicas) 1 }}true{{ end -}}
{{- end -}}

{{/* What cannot work together is said before anything is changed. */}}
{{- define "dcimsum.check" -}}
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

{{/* What the values say to the server. */}}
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
{{- if include "dcimsum.several" . }}
- name: POD_NAMESPACE
  valueFrom:
    fieldRef:
      fieldPath: metadata.namespace
- name: POD_NAME
  valueFrom:
    fieldRef:
      fieldPath: metadata.name
# The server says on this pod whether it is the one at work, and the Service goes by that.
- name: DCIMSUM_POD
  value: $(POD_NAMESPACE)/$(POD_NAME)
{{- end }}
{{- with .Values.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}
