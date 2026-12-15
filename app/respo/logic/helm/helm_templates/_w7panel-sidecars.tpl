{{- define "w7panel.sidecars.podAnnotations" -}}
{{- $root := . -}}
{{- $annotations := dict -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-pod-annotations-template" -}}
  {{- with $template -}}
    {{- $rendered := include . $context | fromYaml | default dict -}}
    {{- range $key, $value := $rendered -}}
      {{- $_ := set $annotations $key $value -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- if $annotations -}}
{{- toYaml $annotations -}}
{{- end -}}
{{- end -}}

{{/*
Render pod annotations from values. Annotation values may contain Helm
expressions (for example, a release revision marker injected for an
environment's imported Nginx child), so evaluate every value uniformly
instead of special-casing a particular annotation key.
*/}}
{{- define "w7panel.podAnnotations" -}}
{{- $root := . -}}
{{- $annotations := dict -}}
{{- range $key, $value := ($root.Values.podAnnotations | default dict) -}}
  {{- $_ := set $annotations $key (tpl (toString $value) $root) -}}
{{- end -}}
{{- range $key, $value := ($root.Values.annotations | default dict) -}}
  {{- $_ := set $annotations $key (tpl (toString $value) $root) -}}
{{- end -}}
{{- $sidecarAnnotations := include "w7panel.sidecars.podAnnotations" $root | fromYaml | default dict -}}
{{- range $key, $value := $sidecarAnnotations -}}
  {{- $_ := set $annotations $key (tpl (toString $value) $root) -}}
{{- end -}}
{{- if $annotations -}}
{{- toYaml $annotations -}}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.mergeHostAliases" -}}
{{- $root := .root -}}
{{- $jobOnly := .jobOnly -}}
{{- $aliasesByIP := dict -}}
{{- $hostnameIPs := dict -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $jobContainerTemplate := index $context.Chart.Annotations "w7panel.com/sidecar-job-container-template" -}}
  {{- if or (not $jobOnly) $jobContainerTemplate -}}
    {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-host-aliases-template" -}}
    {{- with $template -}}
      {{- range $item := (include . $context | fromYamlArray | default list) -}}
        {{- $ip := toString $item.ip -}}
        {{- if not $ip -}}
          {{- fail (printf "sidecar %s rendered a hostAliases item without ip" $sidecar.chart) -}}
        {{- end -}}
        {{- $existing := get $aliasesByIP $ip | default (dict "ip" $ip "hostnames" (list)) -}}
        {{- $hostnames := get $existing "hostnames" | default list -}}
        {{- range $hostname := ($item.hostnames | default list) -}}
          {{- $hostname = toString $hostname -}}
          {{- if hasKey $hostnameIPs $hostname -}}
            {{- $existingIP := get $hostnameIPs $hostname -}}
            {{- if ne $existingIP $ip -}}
              {{- fail (printf "sidecar hostAliases conflict for %s: %s and %s" $hostname $existingIP $ip) -}}
            {{- end -}}
          {{- else -}}
            {{- $_ := set $hostnameIPs $hostname $ip -}}
          {{- end -}}
          {{- if not (has $hostname $hostnames) -}}
            {{- $hostnames = append $hostnames $hostname -}}
          {{- end -}}
        {{- end -}}
        {{- $_ := set $existing "hostnames" $hostnames -}}
        {{- $_ := set $aliasesByIP $ip $existing -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- $items := list -}}
{{- range $ip := (keys $aliasesByIP | sortAlpha) -}}
  {{- $items = append $items (get $aliasesByIP $ip) -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.hostAliases" -}}
{{- include "w7panel.sidecars.mergeHostAliases" (dict "root" . "jobOnly" false) -}}
{{- end -}}

{{- define "w7panel.sidecars.jobHostAliases" -}}
{{- include "w7panel.sidecars.mergeHostAliases" (dict "root" . "jobOnly" true) -}}
{{- end -}}

{{- define "w7panel.sidecars.volumes" -}}
{{- $root := . -}}
{{- $items := list -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-volumes-template" -}}
  {{- with $template -}}
    {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
  {{- end -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.initContainers" -}}
{{- $root := . -}}
{{- $items := list -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-init-template" -}}
  {{- with $template -}}
    {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
  {{- end -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.containers" -}}
{{- $root := . -}}
{{- $items := list -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-container-template" -}}
  {{- with $template -}}
    {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
  {{- end -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.jobInitContainers" -}}
{{- $root := . -}}
{{- $items := list -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $jobContainerTemplate := index $context.Chart.Annotations "w7panel.com/sidecar-job-container-template" -}}
  {{- with $jobContainerTemplate -}}
    {{- $initTemplate := index $context.Chart.Annotations "w7panel.com/sidecar-init-template" -}}
    {{- with $initTemplate -}}
      {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
    {{- end -}}
    {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
  {{- end -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.jobVolumes" -}}
{{- $root := . -}}
{{- $items := list -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := index $root.Subcharts $sidecar.chart -}}
  {{- $jobContainerTemplate := index $context.Chart.Annotations "w7panel.com/sidecar-job-container-template" -}}
  {{- if $jobContainerTemplate -}}
    {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-volumes-template" -}}
    {{- with $template -}}
      {{- $items = concat $items (include . $context | fromYamlArray | default list) -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- if $items -}}
{{ toYaml $items }}
{{- end -}}
{{- end -}}

{{- define "w7panel.sidecars.resources" -}}
{{- $root := . -}}
{{- $artifactConfig := $root.Values.w7panelArtifact | default dict -}}
{{- $sharedResources := get $artifactConfig "sharedSidecarResources" | default false -}}
{{- $artifactServiceAccountTemplate := get $artifactConfig "serviceAccountName" | default "" -}}
{{- $artifactServiceAccountName := "" -}}
{{- if $artifactServiceAccountTemplate -}}
  {{- $artifactServiceAccountName = tpl (toString $artifactServiceAccountTemplate) $root | trim -}}
{{- end -}}
{{- $resources := list -}}
{{- if or (not $sharedResources) $artifactServiceAccountName -}}
{{- range $sidecar := ($root.Values.w7panelSidecars | default list) -}}
  {{- $context := deepCopy (index $root.Subcharts $sidecar.chart) -}}
  {{- if $artifactServiceAccountName -}}
    {{- $_ := set $context "W7PanelArtifact" (dict "serviceAccountName" $artifactServiceAccountName) -}}
  {{- end -}}
  {{- $template := index $context.Chart.Annotations "w7panel.com/sidecar-resources-template" -}}
  {{- with $template -}}
    {{- $rendered := include . $context | trim -}}
    {{- if $rendered -}}
      {{- if $sharedResources -}}
        {{/* Shared objects are owned by the parent, but an independent Pod needs its own bindings. */}}
        {{- range $document := regexSplit "(?m)^---[ \t]*$" $rendered -1 -}}
          {{- $object := fromYaml $document -}}
          {{- if or (eq $object.kind "RoleBinding") (eq $object.kind "ClusterRoleBinding") -}}
            {{- $suffix := printf "%s/%s" $root.Release.Namespace $artifactServiceAccountName | sha256sum | trunc 12 -}}
            {{- $_ := set $object.metadata "name" (printf "%s-%s" ($object.metadata.name | trunc 50 | trimSuffix "-") $suffix) -}}
            {{- $_ := set $object "subjects" (list (dict "kind" "ServiceAccount" "name" $artifactServiceAccountName "namespace" $root.Release.Namespace)) -}}
            {{- $resources = append $resources (toYaml $object) -}}
          {{- end -}}
        {{- end -}}
      {{- else -}}
        {{- $resources = append $resources $rendered -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- end -}}
{{- if $resources -}}
{{ join "\n---\n" $resources }}
{{- end -}}
{{- end -}}

{{/* Collect shared child bindings in deterministic order; only the root emits them. */}}
{{- define "w7panel.sidecars.resourceTree" -}}
{{- $resources := list (include "w7panel.sidecars.resources" .) -}}
{{- range $name := (keys .Subcharts | sortAlpha) -}}
  {{- $child := index $.Subcharts $name -}}
  {{- if (get ($child.Values.w7panelArtifact | default dict) "sharedSidecarResources") -}}
    {{- $resources = append $resources (include "w7panel.sidecars.resourceTree" $child) -}}
  {{- end -}}
{{- end -}}
{{- join "\n---\n" $resources -}}
{{- end -}}

{{- define "w7panel.sidecars.uniqueResources" -}}
{{- if not (get (.Values.w7panelArtifact | default dict) "sharedSidecarResources") -}}
  {{- $seen := dict -}}
  {{- $resources := list -}}
  {{- range $document := regexSplit "(?m)^---[ \t]*$" (include "w7panel.sidecars.resourceTree" .) -1 -}}
    {{- if ($document | trim) -}}
      {{- $object := fromYaml $document -}}
      {{- $emit := true -}}
      {{- if and (eq $object.apiVersion "rbac.authorization.k8s.io/v1") (or (eq $object.kind "RoleBinding") (eq $object.kind "ClusterRoleBinding")) -}}
        {{/* Root bindings win; names are irrelevant when the authorization is identical. */}}
        {{- $key := toJson (list $object.kind ($object.metadata.namespace | default $.Release.Namespace) $object.roleRef $object.subjects) -}}
        {{- if hasKey $seen $key -}}
          {{- $emit = false -}}
        {{- else -}}
          {{- $_ := set $seen $key true -}}
        {{- end -}}
      {{- end -}}
      {{- if $emit -}}
        {{- $resources = append $resources ($document | trim) -}}
      {{- end -}}
    {{- end -}}
  {{- end -}}
  {{- join "\n---\n" $resources -}}
{{- end -}}
{{- end -}}
