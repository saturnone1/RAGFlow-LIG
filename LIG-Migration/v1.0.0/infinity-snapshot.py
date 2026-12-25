"""Read-only logical export; import refuses different existing staging rows.

No embedding is calculated. Full-text/vector indexes are rebuilt from saved rows.
The live service must be quiescent for a final consistent cutover snapshot.
"""
import hashlib
import json
import logging
import re
import sys

logging.disable(logging.CRITICAL)
import infinity
import yaml
from infinity.common import NetworkAddress
from infinity.index import IndexInfo, IndexType


def fingerprint(rows):
    encoded = sorted(json.dumps(row, sort_keys=True, separators=(",", ":"), ensure_ascii=False) for row in rows)
    return hashlib.sha256("\n".join(encoded).encode()).hexdigest()


if sys.argv[1] == "export":
    with open("/ragflow/conf/service_conf.yaml", encoding="utf-8") as stream:
        config = yaml.safe_load(stream)["infinity"]
    host, port = config["uri"].rsplit(":", 1)
    connection = infinity.connect(NetworkAddress(host, int(port)))
    database = connection.get_database("default_db")
    snapshot = []
    for name in database.list_tables().table_names:
        table = database.get_table(name)
        count = table.output(["count(*)"]).to_pl()[0].item()
        rows = []
        for offset in range(0, count, 100):
            rows.extend(table.output(["*"]).offset(offset).limit(100).to_pl()[0].to_dicts())
        if len(rows) != count or table.output(["count(*)"]).to_pl()[0].item() != count:
            raise RuntimeError("Source count changed during snapshot")
        indexes = []
        for index_name in table.list_indexes().index_names:
            index = table.show_index(index_name)
            indexes.append({key: getattr(index, key) for key in ["index_name", "index_type", "index_column_names", "index_function_info", "other_parameters"]})
        snapshot.append(dict(name=name, columns=table.show_columns().rows(), indexes=indexes, rows=rows, sha256=fingerprint(rows)))
    json.dump(snapshot, sys.stdout, ensure_ascii=False)
    connection.disconnect()
else:
    if sys.argv[1] != "import":
        raise ValueError("export or import required")
    connection = infinity.connect(NetworkAddress("infinity", 23817))
    database = connection.get_database("default_db")
    with open(sys.argv[2], encoding="utf-8") as stream:
        snapshot = json.load(stream)
    existing = set(database.list_tables().table_names)
    total = 0
    for item in snapshot:
        if fingerprint(item["rows"]) != item["sha256"]:
            raise RuntimeError("Snapshot row hash mismatch")
        columns = {}
        for name, kind, default, comment in item["columns"]:
            embedding = re.fullmatch(r"Embedding\(([^,]+),(\d+)\)", kind)
            spec = {"type": f"vector,{embedding[2]},{embedding[1]}" if embedding else kind.lower(), "comment": comment}
            if default not in [None, "Null"]:
                if kind.lower() in ["varchar", "json"]:
                    spec["default"] = default
                else:
                    spec["default"] = json.loads(default)
            columns[name] = spec
        if item["name"] in existing:
            table = database.get_table(item["name"])
            saved = table.output(["*"]).to_pl()[0].to_dicts()
            if fingerprint(saved) != item["sha256"]:
                raise RuntimeError("Refusing to overwrite different staging rows")
        else:
            table = database.create_table(item["name"], columns)
            for start in range(0, len(item["rows"]), 20):
                table.insert(item["rows"][start:start+20])
        restored_indexes = set(table.list_indexes().index_names)
        for index in item["indexes"]:
            if index["index_name"] in restored_indexes:
                continue
            kind = next(value for value in IndexType if value.name.lower() == index["index_type"].replace("_", "").lower())
            if index["index_function_info"]:
                raise RuntimeError("Functional index requires an explicitly verified target expression")
            parameters = dict(part.strip().split(" = ", 1) for part in index["other_parameters"].split(",") if part.strip())
            # Infinity 0.7.3 describes this field as encode_type, while the
            # 0.7.5 CREATE INDEX API (also used by official v1 Go code) uses encode.
            if kind == IndexType.Hnsw and "encode_type" in parameters:
                parameters["encode"] = parameters.pop("encode_type")
            table.create_index(index["index_name"], IndexInfo(index["index_column_names"], kind, parameters))
        restored = []
        for offset in range(0, len(item["rows"]), 100):
            restored.extend(table.output(["*"]).offset(offset).limit(100).to_pl()[0].to_dicts())
        if fingerprint(restored) != item["sha256"]:
            raise RuntimeError("Restored row hash mismatch")
        total += len(restored)
    connection.disconnect()
    print(json.dumps(dict(tables=len(snapshot), rows=total, row_hashes_verified=True)))
