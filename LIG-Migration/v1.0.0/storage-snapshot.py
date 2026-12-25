"""모델 로딩 없이 MinIO 현재 객체를 내보내고 격리 저장소에 검증 복원합니다.

export는 읽기 전용이며 삭제/이전 버전 객체는 포함하지 않습니다.
import는 고정된 격리 호스트만 사용하고 같은 키의 다른 내용은 덮어쓰지 않습니다.
"""
import hashlib
import io
import json
import sys
import tarfile

import yaml
from minio import Minio


if sys.argv[1] == "export":
    with open("/ragflow/conf/service_conf.yaml", encoding="utf-8") as stream:
        config = yaml.safe_load(stream)["minio"]
    client = Minio(config["host"], access_key=config["user"], secret_key=config["password"], secure=bool(config.get("secure", False)))
    manifest = []
    with tarfile.open(fileobj=sys.stdout.buffer, mode="w|") as archive:
        for bucket in client.list_buckets():
            for obj in client.list_objects(bucket.name, recursive=True):
                response = client.get_object(bucket.name, obj.object_name)
                try:
                    data = response.read()
                finally:
                    response.close()
                    response.release_conn()
                stat = client.stat_object(bucket.name, obj.object_name)
                if stat.etag != obj.etag or len(data) != obj.size:
                    raise RuntimeError("Source changed during snapshot; retry without promoting")
                name = f"objects/{len(manifest)}"
                info = tarfile.TarInfo(name)
                info.size = len(data)
                archive.addfile(info, io.BytesIO(data))
                manifest.append(dict(bucket=bucket.name, key=obj.object_name, name=name, size=len(data), sha256=hashlib.sha256(data).hexdigest(), content_type=stat.content_type))
        data = json.dumps(manifest).encode()
        info = tarfile.TarInfo("manifest.json")
        info.size = len(data)
        archive.addfile(info, io.BytesIO(data))
else:
    if sys.argv[1] != "import":
        raise ValueError("export or import required")
    client = Minio("minio:9000", access_key="isolated-v1", secret_key="isolated-v1-test-only", secure=False)
    count = size = 0
    with tarfile.open(sys.argv[2]) as archive:
        manifest = json.load(archive.extractfile("manifest.json"))
        for item in manifest:
            data = archive.extractfile(item["name"]).read()
            if hashlib.sha256(data).hexdigest() != item["sha256"]:
                raise RuntimeError("Snapshot hash mismatch")
            if not client.bucket_exists(item["bucket"]):
                client.make_bucket(item["bucket"])
            from minio.error import S3Error
            try:
                existing = client.get_object(item["bucket"], item["key"])
            except S3Error as error:
                if error.code != "NoSuchKey":
                    raise
            else:
                try:
                    if hashlib.sha256(existing.read()).hexdigest() != item["sha256"]:
                        raise RuntimeError("Refusing to overwrite a different staging object")
                finally:
                    existing.close()
                    existing.release_conn()
            client.put_object(item["bucket"], item["key"], io.BytesIO(data), len(data), content_type=item["content_type"] or "application/octet-stream")
            check = client.get_object(item["bucket"], item["key"])
            try:
                if hashlib.sha256(check.read()).hexdigest() != item["sha256"]:
                    raise RuntimeError("Restored object hash mismatch")
            finally:
                check.close()
                check.release_conn()
            count += 1
            size += len(data)
    print(json.dumps(dict(objects=count, bytes=size, sha256_verified=True)))
