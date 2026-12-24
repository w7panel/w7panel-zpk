{{- $releaseNamespace := .Release.Namespace -}}
{{- $defaultPort := .Values.defaultPort -}}
{{- if and (not $defaultPort) .Values.service (hasKey .Values.service "port") .Values.service.port -}}
{{- $defaultPort = .Values.service.port -}}
{{- end -}}
{{- $releaseName := .Release.Name -}}
{{- $group := include "w7panel.appGroupName" .Release -}}
{{- $applicationType := "__APPLICATION_TYPE__" -}}
{{- $applicationIdentify := "__APPLICATION_IDENTIFY__" -}}

{{- define "__cur__.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- .Release.Name }}-{{ $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- $fullName := include "__cur__.fullname" . -}}

apiVersion: w7panel.w7.com/v1alpha1
kind: MicroApp
metadata:
  name: __MICROAPP_RESOURCE_NAME__
  labels:
    w7panel.com/identifie: "__APPLICATION_IDENTIFY__"
    w7panel.com/version: "__APPLICATION_VERSION__"
    w7panel.com/order: "__MICROAPP_ORDER__"
    w7panel.com/group-name: {{ $group | quote }}
    w7.cc/group-name: {{ $group | quote }}
    {{- range .Values.backend_config }}
    role.w7.cc/{{ .role }}: "true"
    {{- end }}
__PRESENTATION_LABEL__
  annotations:
    addon.w7panel.com/manifest-type: "__MANIFEST_TYPE__"
    w7.cc/manifest-type: "__MANIFEST_TYPE__"
__PRESENTATION_ANNOTATION__
spec:
  title: __APP_TITLE__
  frontendUrl: /ui/microapp/__APPLICATION_IDENTIFY__/__APPLICATION_VERSION__/index.html
  
  config-v2:
    props:
      roleConfig:
        {{- range .Values.backend_config }}
        {{ .role }}:
          {{- if eq .load_mode "iframe" }}
          serverUrl: {{ tpl .backend_url $ | quote }}
          {{- else if eq .type "internal" }}
          {{- if eq $applicationType "app-plugin" }}
          serverUrl: {{ tpl .backend_url $ | quote }}
          {{- else }}
          {{- $backendFullName := $fullName -}}
          {{- if ne .backend_url $applicationIdentify -}}
          {{- $backendFullName = default .backend_url (dig .backend_url "fullnameOverride" "" $.Values) -}}
          {{- end }}
          serverUrl: "http://{{ $backendFullName }}.{{ $releaseNamespace }}.svc.cluster.local:{{ default $defaultPort .backend_port }}"
          {{- end }}
          {{- else if eq .type "external" }}
          serverUrl: {{ tpl .backend_url $ | quote }}
          {{- end }}
          load_mode: {{ .load_mode }}
          proxy_request: 
            {{- if .proxy_request.headers }}
            headers:
              {{- range $hkey, $hvalue := .proxy_request.headers }}
              {{ $hkey }}: {{ tpl $hvalue $ }}
              {{- end }}
            {{- end }}
            {{- if .proxy_request.query }}
            query:
              {{- range $qkey, $qvalue := .proxy_request.query }}
              {{ $qkey }}: {{ tpl $qvalue $ }}
              {{- end }}
            {{- end }}
          frontend_props:
            {{- range $fkey, $fvalue := omit (.frontend_props | default dict) "group" }}
            {{ $fkey }}: {{ tpl $fvalue $ }}
            {{- end }}
            group: {{ $group | quote }}
            url: /panel-api/v1/microapp/__MICROAPP_RESOURCE_NAME__/proxy
        {{- end }}
  bindings:
    {{- range .Values.bindings }}
    - name: {{ .name }}
      title: {{ .title }}
      status: {{ .status }}
      support: {{ .support }}
      location: left
      menu:
        {{- range .menu }}
        - displayorder: {{ .displayorder }}
          do: "{{ .do }}"
          title: {{ .title }}
          icon: {{ .icon }}
          {{- if .icon_svg }}
          icon_svg:
          {{- toYaml .icon_svg | nindent 12 }}
          {{- else }}
          icon_svg: null
          {{- end }}
          location: {{ default "left" .location }}
          is_default: {{ .is_default }}
          parent: "{{ .parent }}"
          {{- end }}
      {{- end }}
