"""Native Go v1 deployment documents, with no host control or model services."""

from copy import deepcopy
from pathlib import Path

import yaml

NAMESPACE = "lig-ragflow"
PREFIX = "lig-ragflow-"


def metadata(name):
    return {"name": PREFIX + name, "namespace": NAMESPACE}


def render(images, destination):
    destination.mkdir(parents=True, exist_ok=True)
    docs = [{"apiVersion": "v1", "kind": "Namespace", "metadata": {"name": NAMESPACE}}]
    nginx = (Path(__file__).parent / "nginx.conf").read_text(encoding="utf-8")
    docs.append({"apiVersion": "v1", "kind": "ConfigMap", "metadata": metadata("config"),
                 "data": {"nginx.conf": nginx}})
    shared_env = [{"name": key, "value": value} for key, value in {
        "DOC_ENGINE": "infinity", "DB_TYPE": "mysql", "LIG_CLIENT_OCR_ONLY": "true",
        "MAX_DOCUMENT_UPLOAD_SIZE": "0", "MAX_MULTIPART_CONTENT_LENGTH": "0",
        "RAGFLOW_MCP_ENABLED": "true", "RAGFLOW_MCP_LAUNCH_MODE": "host",
        "ENABLE_REGISTER": "true",
        # 사내 모델/MCP API의 사설 IP 통신을 허용합니다. 개인 OCR 인증은 별도 유지됩니다.
        "ALLOW_ANY_HOST": "true",
    }.items()]
    shared_env.extend({"name": key, "valueFrom": {"secretKeyRef": {
        "name": PREFIX + "secrets", "key": key, "optional": True}}} for key in (
            "LIG_DOCUMENT_PASSWORD_KEY", "RAGFLOW_SECRET_KEY", "LIG_DOCUMENT_PASSWORD_KEY_ID",
            "LIG_DOCUMENT_PASSWORD_PREVIOUS_KEYS", "LIG_PDF_PASSWORD_KEY"))
    config_volume = {"name": "runtime", "secret": {"secretName": PREFIX + "secrets",
                     "items": [{"key": "service_conf.yaml", "path": "service_conf.yaml"}]}}
    config_mount = {"name": "runtime", "mountPath": "/ragflow/conf/service_conf.yaml",
                    "subPath": "service_conf.yaml", "readOnly": True}

    def container(image, command=None, args=None, ports=None):
        result = {"name": "service", "image": image, "imagePullPolicy": "Never"}
        if command:
            result["command"] = command
        if args:
            result["args"] = args
        if ports:
            result["ports"] = [{"name": name, "containerPort": port} for name, port in ports]
        return result

    def workload(name, kind, service, volumes=None, storage=None, replicas=1):
        labels = {"app": "lig-ragflow", "component": name}
        pod = {"containers": [service], "terminationGracePeriodSeconds": 120}
        if volumes:
            pod["volumes"] = volumes
        spec = {"replicas": replicas, "selector": {"matchLabels": labels},
                "template": {"metadata": {"labels": labels}, "spec": pod}}
        if kind == "StatefulSet":
            spec["serviceName"] = PREFIX + name
        else:
            spec["strategy"] = {"type": "Recreate"}
        if storage:
            size, mount = storage
            docs.append({"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": metadata(name),
                         "spec": {"accessModes": ["ReadWriteOnce"], "storageClassName": "local-path",
                                  "resources": {"requests": {"storage": size}}}})
            pod.setdefault("volumes", []).append({"name": "data", "persistentVolumeClaim": {"claimName": PREFIX + name}})
            service.setdefault("volumeMounts", []).append({"name": "data", "mountPath": mount})
        doc = {"apiVersion": "apps/v1", "kind": kind, "metadata": metadata(name), "spec": spec}
        docs.append(doc)
        if service.get("ports"):
            docs.append({"apiVersion": "v1", "kind": "Service", "metadata": metadata(name),
                         "spec": {"selector": labels, "ports": [
                             {"name": port["name"], "port": port["containerPort"], "targetPort": port["name"]}
                             for port in service["ports"]]}})
        return doc

    mysql = container(images["mysql"], args=["--character-set-server=utf8mb4", "--collation-server=utf8mb4_0900_ai_ci"], ports=[("mysql", 3306)])
    mysql["env"] = [{"name": "MYSQL_DATABASE", "value": "rag_flow"}, {"name": "MYSQL_ROOT_PASSWORD", "valueFrom": {
        "secretKeyRef": {"name": PREFIX + "secrets", "key": "MYSQL_ROOT_PASSWORD"}}}]
    mysql["readinessProbe"] = {"tcpSocket": {"port": 3306}, "periodSeconds": 5}
    workload("mysql", "StatefulSet", mysql, storage=("50Gi", "/var/lib/mysql"))
    kv = container(images["kvrocks"], ["kvrocks"], ["-c", "/etc/kvrocks/kvrocks.conf"], [("redis", 6379)])
    kv["securityContext"] = {"runAsUser": 0}
    kv["volumeMounts"] = [{"name": "kv-config", "mountPath": "/etc/kvrocks/kvrocks.conf", "subPath": "kvrocks.conf", "readOnly": True}]
    workload("kvrocks", "StatefulSet", kv, [{"name": "kv-config", "secret": {"secretName": PREFIX + "secrets",
             "items": [{"key": "kvrocks.conf", "path": "kvrocks.conf"}]}}], ("10Gi", "/var/lib/kvrocks"))
    workload("nats", "StatefulSet", container(images["nats"], args=["-js", "-sd", "/data"], ports=[("nats", 4222)]), storage=("10Gi", "/data"))
    minio = container(images["minio"], args=["server", "/data"], ports=[("http", 9000)])
    minio["env"] = [{"name": key, "valueFrom": {"secretKeyRef": {"name": PREFIX + "secrets", "key": key}}}
                    for key in ("MINIO_ROOT_USER", "MINIO_ROOT_PASSWORD")]
    workload("minio", "StatefulSet", minio, storage=("100Gi", "/data"))
    workload("infinity", "StatefulSet", container(images["infinity"], ports=[("http", 23820), ("thrift", 23817)]), storage=("100Gi", "/var/infinity"))
    infrastructure = deepcopy(docs)

    runtime = {}
    for mode, port in (("api", 9380), ("admin", 9381), ("worker", None)):
        args = ["--ingestor" if mode == "worker" else "--" + mode, "--config", "/ragflow/conf/service_conf.yaml"]
        if mode == "worker":
            args += ["--name", "$(POD_NAME)"]
        service = container(images["ragflow"], ["/ragflow/bin/ragflow_server"], args, [("http", port)] if port else None)
        service["env"] = deepcopy(shared_env)
        service["volumeMounts"] = [deepcopy(config_mount)]
        if mode == "worker":
            service["env"].append({"name": "POD_NAME", "valueFrom": {"fieldRef": {"fieldPath": "metadata.name"}}})
        elif mode == "api":
            service["readinessProbe"] = {"tcpSocket": {"port": port}, "periodSeconds": 5}
            service["startupProbe"] = {"tcpSocket": {"port": port}, "periodSeconds": 5, "failureThreshold": 120}
        runtime[mode] = workload(mode, "Deployment", service, [deepcopy(config_volume)])
    web = container(images["ragflow"], ["nginx"], ["-c", "/etc/nginx/lig.conf", "-g", "daemon off;"], [("web", 80)])
    web["volumeMounts"] = [{"name": "nginx", "mountPath": "/etc/nginx/lig.conf", "subPath": "nginx.conf", "readOnly": True}]
    web["readinessProbe"] = {"httpGet": {"path": "/", "port": "web"}, "periodSeconds": 5}
    workload("web", "Deployment", web, [{"name": "nginx", "configMap": {"name": PREFIX + "config"}}])
    mcp = container(images["mcp"], ports=[("http", 8080)])
    mcp["env"] = [{"name": key, "value": value} for key, value in {
        "RAGFLOW_BASE_URL": "http://lig-ragflow-api:9380", "ASPNETCORE_URLS": "http://0.0.0.0:8080",
        "RAGFLOW_WRITES_ENABLED": "true", "RAGFLOW_FILE_WRITES_ENABLED": "false",
    }.items()]
    workload("mcp", "Deployment", mcp)
    policy = {"apiVersion": "networking.k8s.io/v1", "kind": "NetworkPolicy", "metadata": metadata("internal"),
              "spec": {"podSelector": {"matchLabels": {"app": "lig-ragflow"}, "matchExpressions": [
                  {"key": "component", "operator": "In", "values": ["mysql", "kvrocks", "nats", "minio", "infinity", "admin"]}]},
                       "policyTypes": ["Ingress"], "ingress": [{"from": [{"podSelector": {"matchLabels": {"app": "lig-ragflow"}}}]}]}}
    docs.append(policy)
    infrastructure.append(policy)

    def save(name, data):
        (destination / name).write_text(yaml.safe_dump_all(data, allow_unicode=True, sort_keys=False), encoding="utf-8")

    save("ragflow.yaml", docs)
    save("infrastructure.yaml", infrastructure)
    job_spec = deepcopy(runtime["api"]["spec"]["template"])
    # API Service가 일회성 마이그레이션 Pod를 선택하지 않도록 분리합니다.
    job_spec["metadata"]["labels"]["component"] = "migrate"
    job_spec["spec"]["restartPolicy"] = "OnFailure"
    job_spec["spec"]["containers"][0]["args"] = ["--migrate", "--config", "/ragflow/conf/service_conf.yaml"]
    job_spec["spec"]["containers"][0].pop("readinessProbe", None)
    job_spec["spec"]["containers"][0].pop("startupProbe", None)
    save("migrate.yaml", [{"apiVersion": "batch/v1", "kind": "Job", "metadata": metadata("migrate-v1"),
                           "spec": {"backoffLimit": 12, "template": job_spec}}])
    save("kustomization.yaml", [{"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization",
                                "namespace": NAMESPACE, "resources": ["ragflow.yaml"]}])
    access = destination / "access"
    access.mkdir(exist_ok=True)
    ingresses = []
    for name, host, port in (("web", "ragflow.mits3.internal", "web"), ("mcp", "ragflow-mcp.mits3.internal", "http")):
        ingress_metadata = metadata(name)
        # 회사 NGINX Ingress가 기본 1MiB 제한이나 스트리밍 버퍼링을 다시 적용하지 않게 합니다.
        ingress_metadata["annotations"] = {
            "nginx.ingress.kubernetes.io/proxy-body-size": "0",
            "nginx.ingress.kubernetes.io/proxy-request-buffering": "off",
            "nginx.ingress.kubernetes.io/proxy-buffering": "off",
            "nginx.ingress.kubernetes.io/proxy-read-timeout": "3600",
            "nginx.ingress.kubernetes.io/proxy-send-timeout": "3600",
            "nginx.ingress.kubernetes.io/ssl-redirect": "false",
            "nginx.ingress.kubernetes.io/force-ssl-redirect": "false",
        }
        ingresses.append({"apiVersion": "networking.k8s.io/v1", "kind": "Ingress", "metadata": ingress_metadata,
                          "spec": {"ingressClassName": "nginx", "rules": [{"host": host, "http": {"paths": [{"path": "/", "pathType": "Prefix",
                                              "backend": {"service": {"name": PREFIX + name, "port": {"name": port}}}}]}}]}})
    (access / "ingress.yaml").write_text(yaml.safe_dump_all(ingresses, allow_unicode=True, sort_keys=False), encoding="utf-8")
    # 현장 NGINX edge 리소스와 같은 이름으로 갱신하며 기존 namespace의 TLS Secret만 참조합니다.
    company_ingresses = deepcopy(ingresses)
    for ingress in company_ingresses:
        ingress["metadata"]["name"] += "-edge"
        ingress["spec"]["tls"] = [{"hosts": [rule["host"] for rule in ingress["spec"]["rules"]],
                                    "secretName": "internal-wildcard-tls"}]
    (access / "ingress-company.yaml").write_text(
        yaml.safe_dump_all(company_ingresses, allow_unicode=True, sort_keys=False), encoding="utf-8")
