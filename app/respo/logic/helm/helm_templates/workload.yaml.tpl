{{- $group := include "w7panel.appGroupName" .Release -}}
{{- $runtimeConfig := include "common.runtimeConfig" . | fromJson -}}
{{- $resourceLimits := include "common.installResourceLimits" . | fromJson -}}
{{- $rootCtx := dict "Values" (deepCopy .Values) "Chart" .Chart "Release" .Release "Capabilities" .Capabilities "Template" .Template "Files" .Files "Subcharts" .Subcharts -}}

{{/* 传统应用、系统镜像和轻云桌面的镜像版本切换处理：升级时保留运行中的 IMAGE_VERSION，
让镜像、环境变量及 rootfs 路径使用同一版本；仅修改当前 Workload 的 Values 副本。 */}}
{{- $runtimeImageVersion := include "common.resolveRuntimeImageVersion" . | trim -}}
{{- if and (.Values.preserveRuntimeConfig | default false) $runtimeImageVersion -}}
  {{- $_ := set $rootCtx.Values "IMAGE_VERSION" $runtimeImageVersion -}}
{{- end -}}

apiVersion: apps/v1
kind: {{ .Values.workload.kind }}
metadata:
  name: {{ include "common.fullname" . }}
  labels:
    {{- include "common.labels" . | nindent 4 }}
    w7panel.com/group-name: {{ $group | quote }}
    w7.cc/group-name: {{ $group | quote }}
  annotations:
    w7panel.com/group-name: {{ $group | quote }}
    w7.cc/group-name: {{ $group | quote }}
    {{- if $runtimeConfig.selection }}
    addon.w7panel.com/tradition-runtime-config: {{ toJson $runtimeConfig.selection | quote }}
    {{- end }}
    title: {{ .Values.app.title | quote }}
    w7panel.com/title: {{ .Values.app.title | quote }}
spec:
  {{- if not .Values.workload.isDaemonSet }}
  replicas: {{ .Values.replicas }}
  {{- end }}
  {{- if and .Values.workload.isDeployment .Values.workload.updateStrategy }}
  strategy: {{- toYaml .Values.workload.updateStrategy | nindent 4 }}
  {{- end }}
  {{- if .Values.workload.isStatefulSet }}
  serviceName: {{ include "common.serviceName" . }}
  podManagementPolicy: OrderedReady
  {{- end }}
  {{- if and (or .Values.workload.isDaemonSet .Values.workload.isStatefulSet) .Values.workload.updateStrategy }}
  updateStrategy: {{- toYaml .Values.workload.updateStrategy | nindent 4 }}
  {{- end }}
  selector:
    matchLabels:
      {{- include "common.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      {{- $podAnnotations := include "w7panel.podAnnotations" $rootCtx | fromYaml | default dict }}
      {{- if .Values.workload.traditionTool }}
        {{- $_ := set $podAnnotations "app.w7panel.com/tradition-tool-restart-revision" (toString .Release.Revision) }}
      {{- end }}
      {{- with $rootCtx.Values.workload.rootfs }}
        {{- range $layer := . }}
          {{- range $key, $value := $layer }}
            {{- if kindIs "string" $value }}
              {{- $_ := set $layer $key (tpl $value $rootCtx) }}
            {{- end }}
          {{- end }}
        {{- end }}
        {{- $_ := merge $podAnnotations (dict "sysbox/rootfs-rw-layer" (mustToJson .)) }}
      {{- end }}
      {{- if $resourceLimits.bandwidth }}
        {{- $_ := set $podAnnotations "kubernetes.io/ingress-bandwidth" $resourceLimits.bandwidth }}
        {{- $_ := set $podAnnotations "kubernetes.io/egress-bandwidth" $resourceLimits.bandwidth }}
      {{- end }}
      {{- if $podAnnotations }}
      annotations: {{- toYaml $podAnnotations | nindent 8 }}
      {{- end }}
      labels:
        {{- include "common.selectorLabels" . | nindent 8 }}
        w7panel.com/identifie: {{ .Values.app.identify | quote }}
        w7.cc/identifie: {{ .Values.app.identify | quote }}
        w7panel.com/group-name: {{ $group | quote }}
        w7.cc/group-name: {{ $group | quote }}
    spec:
      {{- with $resourceLimits.podLimits }}
      resources:
        limits: {{- toYaml . | nindent 10 }}
      {{- end }}
      {{- $root := $rootCtx }}
      {{- if ne .Values.hostUsers nil }}
      hostUsers: {{ .Values.hostUsers }}
      {{- end }}
      {{- $sidecarHostAliases := include "w7panel.sidecars.hostAliases" . }}
      {{- if $sidecarHostAliases }}
      hostAliases:
        {{- $sidecarHostAliases | nindent 8 }}
      {{- end }}
      {{- if .Values.runtimeClass.enable }}
      runtimeClassName: {{ .Values.runtimeClass.name }}
      {{- if contains "sysbox-runc" .Values.runtimeClass.name }}
      enableServiceLinks: false
      {{- end }}
      {{- end }}

      {{- $podVolumes := .Values.volumes }}
      {{- $sidecarVolumes := include "w7panel.sidecars.volumes" . }}
      {{- if .Values.workload.isStatefulSet }}
      {{- $claimTemplateNames := dict }}
      {{- range .Values.volumeClaimTemplates }}
      {{- $_ := set $claimTemplateNames .metadata.name true }}
      {{- end }}
      {{- $filteredVolumes := list }}
      {{- range .Values.volumes }}
      {{- if not (and .persistentVolumeClaim (hasKey $claimTemplateNames .name)) }}
      {{- $filteredVolumes = append $filteredVolumes . }}
      {{- end }}
      {{- end }}
      {{- $podVolumes = $filteredVolumes }}
      {{- end }}
      {{- if or $podVolumes $sidecarVolumes }}
      volumes:
        {{- if $podVolumes }}
        {{- include "common.volumesToYaml" (dict "root" $rootCtx "volumes" $podVolumes) | nindent 8 }}
        {{- end }}
        {{- $sidecarVolumes | nindent 8 }}
      {{- end }}

      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      serviceAccountName: {{ include "common.serviceAccountName" . }}
      {{- with .Values.affinity }}
      affinity:
        {{- tpl (toYaml .) $rootCtx | nindent 8 }}
      {{- end }}

      containers:
      {{- range .Values.containers }}
      {{- if not .isInitContainer }}
      {{- $container := deepCopy . }}
      {{- range $field, $value := (get $runtimeConfig.containers .name | default dict) }}
        {{- $_ := set $container $field $value }}
      {{- end }}
      {{- with $container }}
        - name: {{ .name }}
          image: "{{ .image.repository }}:{{ tpl .image.tag $rootCtx }}"
          imagePullPolicy: {{ .image.pullPolicy }}
          {{- with .workingDir }}
          workingDir: {{ . | quote }}
          {{- end }}
          {{- with .command }}
          command: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .args }}
          args: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .ports }}
          ports: {{- toYaml . | nindent 12 }}
          {{- end }}
          env: 
            {{- with .env }}
            {{- include "common.containerEnv" (dict "root" $rootCtx "env" .) | nindent 12 }}
            {{- end }}
            {{- if $rootCtx.Values.startParams }}
            {{- range $qkey, $qvalue := $rootCtx.Values.startParams }}
            - name: {{ $qkey }}
              value: {{ tpl $qvalue $rootCtx | quote }}
            {{- end }}
            {{- end }}
          {{- with (get $resourceLimits.containers .name) }}
          resources: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .volumeMounts }}
          volumeMounts: {{- tpl (toYaml .) $rootCtx | nindent 12 }}
          {{- end }}
          {{- with .livenessProbe }}
          livenessProbe: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .startupProbe }}
          startupProbe: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .readinessProbe }}
          readinessProbe: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .lifecycle }}
          lifecycle: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .securityContext }}
          securityContext: {{- toYaml . | nindent 12 }}
          {{- end }}
      {{- end }}
      {{- end }}
      {{- end }}
      {{- include "w7panel.sidecars.containers" . | nindent 8 }}

      {{- $hasInit := false }}
      {{- range .Values.containers }}
        {{- if .isInitContainer }}
          {{- $hasInit = true }}
        {{- end }}
      {{- end }}
      {{- $sidecarInitContainers := include "w7panel.sidecars.initContainers" . }}
      {{- if or $hasInit $sidecarInitContainers }}
      initContainers:
        {{- range .Values.containers }}
        {{- if .isInitContainer }}
        - name: {{ .name }}
          image: "{{ .image.repository }}:{{ tpl .image.tag $rootCtx }}"
          imagePullPolicy: {{ .image.pullPolicy }}
          {{- with .workingDir }}
          workingDir: {{ . | quote }}
          {{- end }}
          {{- with .command }}
          command: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .args }}
          args: {{- toYaml . | nindent 12 }}
          {{- end }}
          env:
            {{- with .env }}
            {{- include "common.containerEnv" (dict "root" $rootCtx "env" .) | nindent 12 }}
            {{- end }}
            {{- if $rootCtx.Values.startParams }}
            {{- range $qkey, $qvalue := $rootCtx.Values.startParams }}
            - name: {{ $qkey }}
              value: {{ tpl $qvalue $rootCtx | quote }}
          {{- end }}
          {{- end }}
          {{- with (get $resourceLimits.containers .name) }}
          resources: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- with .volumeMounts }}
          volumeMounts: {{- tpl (toYaml .) $rootCtx | nindent 12 }}
          {{- end }}
          {{- with .securityContext }}
          securityContext: {{- toYaml . | nindent 12 }}
          {{- end }}
      {{- end }}
      {{- end }}
        {{- $sidecarInitContainers | nindent 8 }}
  {{- end }}
  {{- if and .Values.workload.isStatefulSet .Values.volumeClaimTemplates }}
  volumeClaimTemplates:
    {{- tpl (toYaml .Values.volumeClaimTemplates) . | nindent 4 }}
  {{- end }}
