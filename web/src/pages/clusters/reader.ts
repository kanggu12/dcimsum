// The commands that make a token for dcimsum in a Kubernetes and print what its form asks for: the
// address, the certificate of the authority and the token. What they make is the manifest of the
// install guide, which a test of the server holds this against.
const manifest = `apiVersion: v1
kind: ServiceAccount
metadata:
  name: dcimsum-reader
  namespace: kube-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: dcimsum-reader
rules:
  - apiGroups: [""]
    resources: [nodes, pods]
    verbs: [get, list]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: dcimsum-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: dcimsum-reader
subjects:
  - kind: ServiceAccount
    name: dcimsum-reader
    namespace: kube-system
---
# A token that lasts until this Secret is deleted.
apiVersion: v1
kind: Secret
type: kubernetes.io/service-account-token
metadata:
  name: dcimsum-reader
  namespace: kube-system
  annotations:
    kubernetes.io/service-account.name: dcimsum-reader
`;

export const readerCommands = `kubectl apply -f - <<'EOF'
${manifest}EOF
kubectl config view --minify -o go-template='{{(index .clusters 0).cluster.server}}{{"\\n"}}'
kubectl -n kube-system get secret dcimsum-reader -o go-template='{{index .data "ca.crt"}}{{"\\n"}}{{.data.token | base64decode}}{{"\\n"}}'
`;
