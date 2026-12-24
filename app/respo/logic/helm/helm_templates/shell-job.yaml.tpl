{{- if gt (len .Values.jobs) 0 }}
  {{- $root := . }}
  {{- $group := include "w7panel.appGroupName" .Release }}
  {{- range $job := .Values.jobs }}
---
apiVersion: batch/v1
kind: Job
metadata:
  name: {{ include "common.fullname" $root }}-job-{{ $job.name }}
  labels:
    {{- include "common.labels" $root | nindent 4 }}
    group: {{ $group | quote }}
    w7panel.com/group-name: {{ $group | quote }}
    w7.cc/group-name: {{ $group | quote }}
    w7panel.com/job-source: appgroup
  annotations:
    w7panel.com/title: {{ $job.title | default $job.name | quote }}
  {{- if ne $job.type "custom" }}
    w7panel.com/skip-appgroup-scheduling: "true"
    helm.sh/hook: {{ $job.type }}
    helm.sh/hook-weight: "{{ $job.weight }}"
    helm.sh/hook-delete-policy: before-hook-creation,hook-succeeded
  {{- else }}
    w7panel.com/group-name: {{ $group | quote }}
    addon.w7panel.com/custom-hook: 'true'
    {{- end }}
spec:
  suspend: {{ eq $job.type "custom" }}
  backoffLimit: 2
  ttlSecondsAfterFinished: 60
  template:
    metadata:
      labels:
        group: {{ $group | quote }}
        w7panel.com/group-name: {{ $group | quote }}
        w7.cc/group-name: {{ $group | quote }}
        w7panel.com/job-source: appgroup
      {{- $podAnnotations := include "w7panel.jobPodAnnotations" $root | fromYaml | default dict }}
      {{- $_ := unset $podAnnotations "w7panel.com/group-name" }}
      {{- if ne $job.type "custom" }}
        {{- $_ := set $podAnnotations "w7panel.com/skip-appgroup-scheduling" "true" }}
      {{- else }}
        {{- $_ := unset $podAnnotations "w7panel.com/skip-appgroup-scheduling" }}
      {{- end }}
      {{- if $podAnnotations }}
      annotations:
        {{- toYaml $podAnnotations | nindent 8 }}
      {{- end }}
    spec:
      {{- $jobSidecarVolumes := include "w7panel.sidecars.jobVolumes" $root }}
      {{- $jobSidecarInitContainers := include "w7panel.sidecars.jobInitContainers" $root }}
      {{- $jobSidecarHostAliases := include "w7panel.sidecars.jobHostAliases" $root }}
      restartPolicy: Never
      {{- if $jobSidecarHostAliases }}
      hostAliases:
        {{- $jobSidecarHostAliases | nindent 8 }}
      {{- end }}
      serviceAccountName: {{ include "common.serviceAccountName" $root }}
      {{- $jobSettings := $root.Values.job | default dict }}
      {{- $jobAffinity := $jobSettings.affinity }}
      {{- if or (contains "pre-install" $job.type) (eq $job.type "post-delete") }}
        {{- $jobAffinity = $jobSettings.preferredAffinity }}
      {{- end }}
      {{- with $jobAffinity }}
      affinity:
        {{- tpl (toYaml .) $root | nindent 8 }}
      {{- end }}
      {{- if or $root.Values.volumes $jobSidecarVolumes }}
      volumes:
        {{- if $root.Values.volumes }}
        {{- include "common.volumesToYaml" (dict "root" $root "volumes" $root.Values.volumes) | nindent 8 }}
        {{- end }}
        {{- $jobSidecarVolumes | nindent 8 }}
      {{- end }}
      {{- if $jobSidecarInitContainers }}
      initContainers:
        {{- $jobSidecarInitContainers | nindent 8 }}
      {{- end }}
      containers:
        - name: {{ $job.name }}
          {{- if $job.image }}
          image: {{ $job.image | quote }}
          {{- else }}
          image: "{{ $job.container.image.repository }}:{{ tpl $job.container.image.tag $root }}"
          {{- end }}
          imagePullPolicy: {{ $job.container.image.pullPolicy | default "IfNotPresent" }}
          {{- with $job.container.workingDir }}
          workingDir: {{ . | quote }}
          {{- end }}
          command: ["/bin/sh", "-c"]
          args:
            - {{ tpl $job.shell $root | quote }}
          env:
            {{- with $job.container.env }}
            {{- include "common.containerEnv" (dict "root" $root "env" .) | nindent 12 }}
            {{- end }}
            {{- if $root.Values.startParams }}
            {{- range $k, $v := $root.Values.startParams }}
            - name: {{ $k | quote }}
              value: {{ tpl $v $root | quote }}
            {{- end }}
            {{- end }}
          {{- with $job.container.resources }}
          resources: {{- toYaml . | nindent 12 }}
          {{- end }}
          {{- $renderedVolumeMounts := include "common.jobVolumeMountsToYaml" (dict "root" $root "mounts" $job.container.volumeMounts) }}
          {{- if $renderedVolumeMounts }}
          volumeMounts: {{- $renderedVolumeMounts | nindent 12 }}
          {{- end }}
          {{- with $job.container.securityContext }}
          securityContext: {{- toYaml . | nindent 12 }}
          {{- end }}
    {{- end }}
{{- end }}
