{{- $sa := include "common.serviceAccountName" . }}
{{- $name := printf "w7panel-runtime-%s" (printf "%s/%s" .Release.Namespace $sa | sha256sum | trunc 32) }}
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicy
metadata:
  name: {{ $name }}
  labels:
    {{- include "common.labels" . | nindent 4 }}
spec:
  failurePolicy: Fail
  paramKind:
    apiVersion: v1
    kind: ServiceAccount
  matchConstraints:
    resourceRules:
      - apiGroups: ["apps"]
        apiVersions: ["v1"]
        operations: ["UPDATE"]
        resources: [deployments, statefulsets, daemonsets, replicasets, deployments/scale, statefulsets/scale, replicasets/scale]
      - apiGroups: [""]
        apiVersions: ["v1"]
        operations: ["UPDATE"]
        resources: [pods, pods/resize, serviceaccounts]
  matchConditions:
    - name: restricted-account
      expression: >-
        params != null && has(params.metadata.labels) &&
        'w7panel.com/restrict-resources' in params.metadata.labels &&
        params.metadata.labels['w7panel.com/restrict-resources'] == 'true'
    - name: actor-or-account
      expression: >-
        request.resource.resource == 'serviceaccounts'
        ? request.namespace == params.metadata.namespace && request.name == params.metadata.name
        : request.userInfo.username == 'system:serviceaccount:' + params.metadata.namespace + ':' + params.metadata.name
  variables:
    - name: workload
      expression: >-
        request.resource.resource != 'serviceaccounts' &&
        (!has(request.subResource) || request.subResource == '')
    - name: pods
      expression: >-
        [oldObject, object].map(o, request.resource.resource == 'pods' ? o.spec : o.spec.template.spec)
    - name: annotations
      expression: >-
        [oldObject, object].map(o, [
          has(o.metadata.annotations) ? o.metadata.annotations : {},
          request.resource.resource != 'pods' && has(o.spec.template.metadata) && has(o.spec.template.metadata.annotations)
          ? o.spec.template.metadata.annotations : {}
        ])
    - name: containers
      expression: >-
        variables.pods.map(p,
          p.containers.map(c, [dyn('container'), dyn(c.name), dyn(has(c.resources) ? c.resources : {})]) +
          (has(p.initContainers) ? p.initContainers.map(c, [dyn('init'), dyn(c.name), dyn(has(c.resources) ? c.resources : {})]) : []) +
          [[dyn('pod'), dyn(''), dyn(has(p.resources) ? p.resources : {})]])
    - name: resources
      expression: >-
        variables.containers.map(group, group.map(c, [
          dyn(c[0]), dyn(c[1]), dyn('claims' in c[2] ? c[2].claims : []),
          dyn(['requests','limits'].map(field, field in c[2] ? c[2][field] : {}))
        ]))
  validations:
    - expression: >-
        request.resource.resource != 'serviceaccounts' ||
        (has(object.metadata.labels) && 'w7panel.com/restrict-resources' in object.metadata.labels &&
         object.metadata.labels['w7panel.com/restrict-resources'] == 'true')
      message: 禁止移除应用运行账号资源限制标签
    - expression: >-
        request.resource.resource == 'serviceaccounts' ||
        (variables.workload && request.namespace == params.metadata.namespace &&
         variables.pods.all(p, has(p.serviceAccountName) && p.serviceAccountName == params.metadata.name))
      message: 应用运行账号只能更新本命名空间使用自身账号的工作负载，禁止 scale 和 resize
    - expression: >-
        !variables.workload || [0,1].all(i,
          ['kubernetes.io/ingress-bandwidth','kubernetes.io/egress-bandwidth','w7.cc/bandwidth'].all(k,
            (k in variables.annotations[0][i]) == (k in variables.annotations[1][i]) &&
            (!(k in variables.annotations[0][i]) || variables.annotations[0][i][k] == variables.annotations[1][i][k])))
      message: 应用运行账号不能修改带宽注解
    - expression: >-
        !variables.workload ||
        (size(variables.resources[0]) == size(variables.resources[1]) &&
         variables.resources[0].all(a, variables.resources[1].exists(b,
           a[0] == b[0] && a[1] == b[1] && a[2] == b[2] &&
           [0,1].all(i, [a[3][i],b[3][i]].all(m, m.all(k,
             !(k in ['cpu','memory'] || k.lowerAscii().contains('gpu') || k.startsWith('nvidia.com/mig-')) ||
             (k in a[3][i] && k in b[3][i] && quantity(a[3][i][k]).compareTo(quantity(b[3][i][k])) == 0)))))))
      message: 应用运行账号不能增删容器或修改 CPU、内存、GPU 和资源申领
---
apiVersion: admissionregistration.k8s.io/v1
kind: ValidatingAdmissionPolicyBinding
metadata:
  name: {{ $name }}
  labels:
    {{- include "common.labels" . | nindent 4 }}
spec:
  policyName: {{ $name }}
  validationActions: [Deny]
  paramRef:
    namespace: {{ .Release.Namespace | quote }}
    name: {{ $sa | quote }}
    parameterNotFoundAction: Allow
