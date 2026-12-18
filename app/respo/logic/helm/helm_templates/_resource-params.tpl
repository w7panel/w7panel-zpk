{{/* Resource startup values are optional application inputs, never env entries. */}}
{{- define "common.installResourceLimits" -}}
{{- $result := dict "containers" (dict) "podLimits" (dict) "bandwidth" "" -}}
{{- $config := .Values.resourceConfig | default dict -}}
{{- $parameters := get $config "parameters" | default dict -}}
{{/* 每个应用独立分配。DaemonSet 每个节点一份，零副本保留单份模板。 */}}
{{- $replicas := 1 -}}
{{- if not .Values.workload.isDaemonSet -}}
  {{- $replicas = max 1 (int64 .Values.replicas) -}}
{{- end -}}
{{- $gpu := 0 -}}
{{- range $kind, $name := $parameters -}}
  {{- $raw := toString (get $.Values $name | default "") | trim -}}
  {{- if not $raw -}}{{- continue -}}{{- end -}}
  {{- if not (regexMatch "^[0-9]+(\\.[0-9]+)?$" $raw) -}}{{- fail (printf "%s 资源参数必须为正数" $kind) -}}{{- end -}}
  {{- $number := float64 $raw -}}
  {{- if or (le $number 0.0) (gt $number 1000000000.0) -}}{{- fail (printf "%s 资源参数超出范围" $kind) -}}{{- end -}}
  {{- $total := $number -}}
  {{- if eq $kind "cpu" -}}{{- $total = mulf $number 1000 | float64 -}}{{- end -}}
  {{- if eq $kind "memory" -}}{{- $total = mulf $number 1048576 | float64 -}}{{- end -}}
  {{- if eq $kind "bandwidth" -}}{{- $total = mulf $number 1000000 | float64 -}}{{- end -}}
  {{- if ne $total (floor $total) -}}{{- fail (printf "%s 资源参数精度无效" $kind) -}}{{- end -}}
  {{- if eq $kind "gpu" -}}
    {{- $gpu = int64 $total -}}
    {{- continue -}}
  {{- end -}}
  {{- $amount := div (int64 $total) $replicas -}}
  {{- if lt $amount 1 -}}{{- fail (printf "%s 资源限制过小，无法分配给全部副本" $kind) -}}{{- end -}}
  {{- if eq $kind "bandwidth" -}}
    {{- $_ := set $result "bandwidth" (printf "%d" $amount) -}}
    {{- if eq (mod $amount 1000000) 0 -}}
      {{- $_ := set $result "bandwidth" (printf "%dM" (div $amount 1000000)) -}}
    {{- end -}}
  {{- else -}}
    {{- $unit := ternary "m" "" (eq $kind "cpu") -}}
    {{- $_ := set $result.podLimits $kind (printf "%d%s" $amount $unit) -}}
  {{- end -}}
{{- end -}}

{{/* 只移除由安装参数接管的容器配置。init 容器保留未覆盖的维度。 */}}
{{- $containers := list -}}
{{- range .Values.containers -}}
  {{- $resources := deepCopy (.resources | default dict) -}}
  {{- $managed := $parameters -}}
  {{- if .isInitContainer -}}
    {{- $managed = $result.podLimits -}}
  {{- else -}}
    {{- $containers = append $containers .name -}}
  {{- end -}}
  {{- range $section := list "limits" "requests" -}}
    {{- $entries := get $resources $section | default dict -}}
    {{- range $kind, $_ := $managed -}}
      {{- if eq $kind "gpu" -}}{{- $_ := unset $entries "nvidia.com/gpu" -}}{{- end -}}
      {{- if has $kind (list "cpu" "memory") -}}{{- $_ := unset $entries $kind -}}{{- end -}}
    {{- end -}}
    {{- if not $entries -}}{{- $_ := unset $resources $section -}}{{- end -}}
  {{- end -}}
  {{- $_ := set $result.containers .name $resources -}}
{{- end -}}

{{/* GPU 仍按容器权重分配整数卡，余数归第一个参与分配的容器。 */}}
{{- if $gpu -}}
  {{- if not $containers -}}{{- fail "GPU 资源配置需要普通应用容器" -}}{{- end -}}
  {{- $weights := deepCopy (get ($config.weights | default dict) "gpu" | default dict) -}}
  {{- $sum := 0 -}}
  {{- range $containers -}}{{- $sum = add $sum (get $weights . | default 0) -}}{{- end -}}
  {{- if eq $sum 0 -}}
    {{- $_ := set $weights (first $containers) 1 -}}
    {{- $sum = 1 -}}
  {{- end -}}
  {{- $allocated := dict -}}
  {{- $remaining := $gpu -}}
  {{- $first := "" -}}
  {{- range $containers -}}
    {{- $weight := int64 (get $weights . | default 0) -}}
    {{- if gt $weight 0 -}}
      {{- if not $first -}}{{- $first = . -}}{{- end -}}
      {{- $amount := div (mul $gpu $weight) $sum -}}
      {{- $_ := set $allocated . $amount -}}
      {{- $remaining = sub $remaining $amount -}}
    {{- end -}}
  {{- end -}}
  {{- $_ := set $allocated $first (add (get $allocated $first) $remaining) -}}
  {{- range $container, $amount := $allocated -}}
    {{- $entry := get $result.containers $container -}}
    {{- range $section := list "limits" "requests" -}}
      {{- $values := get $entry $section | default dict -}}
      {{- $_ := set $values "nvidia.com/gpu" (printf "%d" $amount) -}}
      {{- $_ := set $entry $section $values -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- toJson $result -}}
{{- end -}}
