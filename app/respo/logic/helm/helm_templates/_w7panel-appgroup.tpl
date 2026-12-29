{{/* Match the panel's cluster-scoped AppGroup name, including for subcharts. */}}
{{- define "w7panel.appGroupName" -}}
{{- if and .Namespace (ne .Namespace "default") -}}{{ .Namespace }}.{{- end -}}
{{- .Name -}}
{{- end -}}

{{- define "w7panel.appGroupLabels" -}}
{{- $name := include "w7panel.appGroupName" . -}}
w7panel.com/group-name: {{ $name | quote }}
w7.cc/group-name: {{ $name | quote }}
{{- end -}}
