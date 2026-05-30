#!/usr/bin/env bash
# scripts/k8s-deploy.sh — Build, push, and deploy to Kubernetes.

set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE="${IMAGE:-yourorg/metrics-alerting:latest}"
NAMESPACE="metrics-alerting"

cmd="${1:-deploy}"

case "$cmd" in
  build)
    echo "▶ Building Docker image: ${IMAGE}"
    docker build -t "${IMAGE}" .
    ;;
  push)
    echo "▶ Pushing: ${IMAGE}"
    docker push "${IMAGE}"
    ;;
  deploy)
    echo "▶ Building and pushing image..."
    docker build -t "${IMAGE}" .
    docker push "${IMAGE}"
    echo "▶ Applying Kubernetes manifests..."
    kubectl apply -f k8s/metrics-alerting.yaml
    echo "▶ Waiting for rollout..."
    kubectl rollout status deployment/metrics-alerting -n "${NAMESPACE}" --timeout=120s
    echo ""
    echo "✅ Deployed!"
    echo "   Dashboard (NodePort): http://$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[0].address}'):30808"
    ;;
  status)
    kubectl get pods,svc,hpa -n "${NAMESPACE}"
    ;;
  logs)
    kubectl logs -l app=metrics-alerting -n "${NAMESPACE}" --follow --tail=100
    ;;
  port-forward)
    echo "▶ Port-forwarding localhost:8080 → service:80"
    kubectl port-forward svc/metrics-alerting 8080:80 -n "${NAMESPACE}"
    ;;
  teardown)
    echo "▶ Deleting namespace ${NAMESPACE}..."
    kubectl delete namespace "${NAMESPACE}" --ignore-not-found
    ;;
  *)
    echo "Usage: $0 {build|push|deploy|status|logs|port-forward|teardown}"
    exit 1
    ;;
esac
