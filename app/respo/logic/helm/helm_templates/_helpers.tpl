{{/*
Expand the name of the chart.
*/}}
{{- define "common.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "common.fullname" -}}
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
{{- define "common.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "common.labels" -}}
helm.sh/chart: {{ include "common.chart" . }}
{{ include "common.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
w7panel.com/identifie: __IDENTIFY__
{{- end }}

{{/*
Selector labels
*/}}
{{- define "common.selectorLabels" -}}
app: {{ include "common.fullname" . }}
{{- end }}

{{/*
Render annotations for Job pods. Sysbox rootfs persistence belongs to the
application workload and must not be attached to short-lived Job pods.
*/}}
{{- define "w7panel.jobPodAnnotations" -}}
{{- $annotations := include "w7panel.podAnnotations" . | fromYaml | default dict -}}
{{- $_ := unset $annotations "sysrunc.io/rootfs-rw-layer" -}}
{{- if $annotations -}}
{{- toYaml $annotations -}}
{{- end -}}
{{- end -}}

{{/*
Create the name of the service account to use
*/}}
{{- define "common.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- $artifactChart := dict "Name" ((.Values.global | default dict).name | default .Chart.Name | lower) -}}
{{- $artifactContext := dict "Chart" $artifactChart "Values" .Values "Release" .Release -}}
{{- default (include "common.fullname" $artifactContext) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Create the name of the service to use
*/}}
{{- define "common.serviceName" -}}
{{ include "common.fullname" . }}
{{- end }}

{{/*
Keep RANDOM_DIR mounts stable across upgrades. Existing workloads are the
source of truth; new installations use the original deterministic fallback.
*/}}
{{- define "common.resolveStableSubPath" -}}
{{- $root := .root -}}
{{- $containerName := .containerName -}}
{{- $volumeName := .volumeName -}}
{{- $mountPath := .mountPath -}}
{{- $fallback := printf "%s|%s|%s|%s|%s|%s" $root.Release.Name $root.Release.Namespace $root.Chart.Name $containerName $volumeName $mountPath | sha256sum | trunc 12 -}}
{{- $workloadName := include "common.fullname" $root -}}
{{- $existing := lookup "apps/v1" "Deployment" $root.Release.Namespace $workloadName -}}
{{- if not $existing -}}
  {{- $existing = lookup "apps/v1" "StatefulSet" $root.Release.Namespace $workloadName -}}
{{- end -}}
{{- if not $existing -}}
  {{- $existing = lookup "apps/v1" "DaemonSet" $root.Release.Namespace $workloadName -}}
{{- end -}}
{{- $existingSubPath := "" -}}
{{- if $existing -}}
  {{- $spec := default (dict) (index $existing "spec") -}}
  {{- $template := default (dict) (index $spec "template") -}}
  {{- $podSpec := default (dict) (index $template "spec") -}}
  {{- $containerGroups := list (default (list) (index $podSpec "containers")) (default (list) (index $podSpec "initContainers")) -}}
  {{- range $containers := $containerGroups -}}
    {{- range $container := $containers -}}
      {{- if eq (default "" $container.name) $containerName -}}
        {{- range $mount := (default (list) $container.volumeMounts) -}}
          {{- if and (eq $existingSubPath "") (eq (default "" $mount.name) $volumeName) (eq (default "" $mount.mountPath) $mountPath) (ne (default "" $mount.subPath) "") -}}
            {{- $existingSubPath = $mount.subPath -}}
          {{- end -}}
        {{- end -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- default $fallback $existingSubPath -}}
{{- end }}

{{/*
Keep the externally switched image version when upgrading traditional
applications and system images through preserveRuntimeConfig. A new installation, an
offline render, or a workload without IMAGE_VERSION falls back to the value
passed to Helm.
*/}}
{{- define "common.resolveRuntimeImageVersion" -}}
{{- $root := . -}}
{{- $fallback := toString (get $root.Values "IMAGE_VERSION") -}}
{{- $runtimeVersion := "" -}}
{{- if ($root.Values.preserveRuntimeConfig | default false) -}}
  {{- $workloadName := include "common.fullname" $root -}}
  {{- $workloadKind := $root.Values.workload.kind | default "Deployment" -}}
  {{- $existing := lookup "apps/v1" $workloadKind $root.Release.Namespace $workloadName -}}
  {{- if $existing -}}
    {{- $spec := default (dict) (index $existing "spec") -}}
    {{- $template := default (dict) (index $spec "template") -}}
    {{- $podSpec := default (dict) (index $template "spec") -}}
    {{- range $container := (default (list) (index $podSpec "containers")) -}}
      {{- range $env := (default (list) $container.env) -}}
        {{- if and (eq $runtimeVersion "") (eq (default "" $env.name) "IMAGE_VERSION") (ne (default "" $env.value) "") -}}
          {{- $runtimeVersion = toString $env.value -}}
        {{- end -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- default $fallback $runtimeVersion -}}
{{- end }}

{{/*
Create pull secrets
*/}}
{{- define "common.pullSecrets" -}}
{{- if .Values.image.pullSecrets }}
imagePullSecrets:
{{ toYaml .Values.image.pullSecrets | indent 2 }}
{{- end }}
{{- end }}


{{/*
Renders a list of volumes with proper handling of PVC and global PVC_NAME.
Usage:
  {{ include "common.volumesToYaml" (dict "root" $ "volumes" .Values.volumes) }}
*/}}
{{- define "common.volumesToYaml" }}
{{- $root := .root }}
{{- $volumes := .volumes }}

{{- if $volumes }}
{{- range $vol := $volumes }}
- name: {{ $vol.name | quote }}
  {{- if $vol.persistentVolumeClaim }}
  persistentVolumeClaim:
    {{ $claimName := dig "persistentVolumeClaim" "claimName" "" $vol }}
    {{ $claim := toString $claimName }}
    {{ if eq $claim "" }}
      {{- if eq (dig "mode" "" ($root.Values.storage | default dict)) "device" -}}
        {{ $claim = include "common.storageClaimName" $root }}
      {{- else -}}
        {{ $claim = toString (get $root.Values "PVC_NAME") }}
      {{- end -}}
    {{ end }}
    claimName: {{ include "common.resolveStorageClaim" (dict "root" $root "name" $vol.name "claim" (tpl $claim $root)) | quote }}
  {{- else }}
    {{- /* Reconstruct the volume spec without 'name' and 'persistentVolumeClaim' */}}
    {{- $spec := dict }}
    {{- range $key, $value := $vol }}
      {{- if and (ne $key "name") (ne $key "persistentVolumeClaim") }}
        {{- $_ := set $spec $key $value }}
      {{- end }}
    {{- end }}
    {{- if empty $spec }}
  emptyDir: {}
    {{- else }}
    {{- toYaml $spec | nindent 2 }}
    {{- end }}
  {{- end }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Renders only volumeMounts backed by pod volumes.
Used by Job templates, which cannot consume StatefulSet volumeClaimTemplates.
*/}}
{{- define "common.jobVolumeMountsToYaml" }}
{{- $root := .root }}
{{- $mounts := .mounts }}
{{- $allowed := dict }}
{{- range $vol := $root.Values.volumes }}
{{- if $vol.name }}
{{- $_ := set $allowed $vol.name true }}
{{- end }}
{{- end }}
{{- $validMounts := list }}
{{- range $mount := $mounts }}
{{- if hasKey $allowed $mount.name }}
{{- $validMounts = append $validMounts $mount }}
{{- end }}
{{- end }}
{{- if $validMounts }}
{{- tpl (toYaml $validMounts) $root }}
{{- end }}
{{- end }}

{{/* Read only explicitly marked runtime fields; keep new chart defaults otherwise.
The helper returns data as JSON so preserved commands never pass through tpl.
*/}}
{{- define "common.runtimeConfig" -}}
{{- $result := dict "containers" (dict) "selection" (dict) -}}
{{- if (.Values.preserveRuntimeConfig | default false) -}}
  {{- $existing := lookup "apps/v1" (.Values.workload.kind | default "Deployment") .Release.Namespace (include "common.fullname" .) -}}
  {{- if $existing -}}
    {{- $annotations := dig "metadata" "annotations" (dict) $existing -}}
    {{- $raw := get $annotations "addon.w7panel.com/tradition-runtime-config" -}}
    {{- if $raw -}}
      {{- $selection := mustFromJson $raw -}}
      {{- $_ := set $result "selection" $selection -}}
      {{- range $container := dig "spec" "template" "spec" "containers" (list) $existing -}}
        {{- $fields := get (get $selection "containers" | default dict) $container.name | default list -}}
        {{- $overrides := dict -}}
        {{- range $field := list "command" "args" "ports" "livenessProbe" "readinessProbe" "startupProbe" -}}
          {{- if has $field $fields -}}
            {{- $_ := set $overrides $field (get $container $field) -}}
          {{- end -}}
        {{- end -}}
        {{- $_ := set (get $result "containers") $container.name $overrides -}}
      {{- end -}}
      {{- if (get $selection "servicePorts" | default false) -}}
        {{- $service := lookup "v1" "Service" .Release.Namespace (include "common.fullname" .) -}}
        {{- if $service -}}
          {{- $_ := set $result "serviceType" (dig "spec" "type" "ClusterIP" $service) -}}
          {{- $ports := list -}}
          {{- range $port := dig "spec" "ports" (list) $service -}}
            {{- $ports = append $ports (pick $port "name" "port" "targetPort" "protocol" "appProtocol") -}}
          {{- end -}}
          {{- $_ := set $result "servicePorts" $ports -}}
        {{- end -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- toJson $result -}}
{{- end -}}

{{/* When runtime preservation is enabled, keep explicitly marked Service backend replacements.
Only backend name/port is overridden; hosts, paths and all other settings use the new chart.
The writer validates Service names and port values; this helper checks only the JSON structure.
*/}}
{{- define "common.runtimeIngressBackends" -}}
{{- $root := .root -}}
{{- $backends := dict -}}
{{- if ($root.Values.preserveRuntimeConfig | default false) -}}
  {{- $apiVersion := "extensions/v1beta1" -}}
  {{- if semverCompare ">=1.19-0" $root.Capabilities.KubeVersion.GitVersion -}}
    {{- $apiVersion = "networking.k8s.io/v1" -}}
  {{- else if semverCompare ">=1.14-0" $root.Capabilities.KubeVersion.GitVersion -}}
    {{- $apiVersion = "networking.k8s.io/v1beta1" -}}
  {{- end -}}
  {{- $existing := lookup $apiVersion "Ingress" $root.Release.Namespace .name -}}
  {{- $raw := dig "metadata" "annotations" "addon.w7panel.com/ingress-backends" "" $existing -}}
  {{- if $raw -}}
    {{- $backends = mustFromJson $raw -}}
    {{- if not (kindIs "map" $backends) -}}{{- fail "addon.w7panel.com/ingress-backends must be a JSON object" -}}{{- end -}}
    {{- range $target := $backends -}}
      {{- if not (kindIs "map" $target) -}}{{- fail "ingress backend override must contain name and port" -}}{{- end -}}
      {{- if or (not (kindIs "string" $target.name)) (not $target.name) -}}{{- fail "ingress backend override must contain a non-empty name" -}}{{- end -}}
      {{- $port := $target.port -}}
      {{- if not (kindIs "map" $port) -}}{{- fail "ingress backend override port must contain number or name" -}}{{- end -}}
      {{- if or (ne (len $port) 1) (not (or (hasKey $port "number") (hasKey $port "name"))) -}}{{- fail "ingress backend override port must contain exactly one number or name" -}}{{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- toJson $backends -}}
{{- end -}}

{{/* New dedicated claims have a stable name shared by workloads and lifecycle jobs. */}}
{{- define "common.storageClaimName" -}}
{{- if .Values.PVC_NAME -}}
{{- tpl (toString .Values.PVC_NAME) . -}}
{{- else -}}
{{- $base := printf "%s-%s" .Release.Name (.Values.app.identify | replace "_" "-" | lower) -}}
{{- if gt (len $base) 55 -}}
{{- printf "%s-%s-storage" ($base | trunc 46 | trimSuffix "-") ($base | sha256sum | trunc 8) -}}
{{- else -}}
{{- printf "%s-storage" ($base | trimSuffix "-") -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* Existing mounts retain their PVC when installation settings change. */}}
{{- define "common.resolveStorageClaim" -}}
{{- $root := .root -}}
{{- $volumeName := .name -}}
{{- $claim := .claim -}}
{{- $storageMode := dig "mode" "" ($root.Values.storage | default dict) -}}
{{- if or (eq $storageMode "device") (eq $storageMode "partition") -}}
{{- range $kind := list "Deployment" "StatefulSet" "DaemonSet" -}}
{{- $existing := lookup "apps/v1" $kind $root.Release.Namespace (include "common.fullname" $root) -}}
{{- if $existing -}}
{{- range $volume := $existing.spec.template.spec.volumes -}}
{{- if and (eq $volume.name $volumeName) $volume.persistentVolumeClaim -}}
{{- $claim = $volume.persistentVolumeClaim.claimName -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $claim -}}
{{- end -}}

{{/* Render only env values as templates, preserving names and valueFrom. */}}
{{- define "common.containerEnv" -}}
{{- $root := .root -}}
{{- $env := list -}}
{{- range .env -}}
  {{- $item := deepCopy . -}}
  {{- if and (hasKey $item "value") (contains "{{" (toString $item.value)) -}}
    {{- $_ := set $item "value" (tpl (toString $item.value) $root) -}}
  {{- end -}}
  {{- $env = append $env $item -}}
{{- end -}}
{{- toYaml $env -}}
{{- end -}}
