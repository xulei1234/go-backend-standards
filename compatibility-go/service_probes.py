"""用隔离 Compose 实例验证租约过期、PromQL 与 Grafana 数据源查询。"""
import argparse
import base64
import json
import subprocess
import time
import uuid
from urllib import parse, request


def endpoint(service, port):
    addr = subprocess.check_output(
        ["docker", "compose", "port", service, str(port)], text=True
    ).strip()
    return f"http://{addr}"


def call(url, data=None, admin=False):
    headers = {"Content-Type": "application/json"}
    if admin:
        headers["Authorization"] = "Basic " + base64.b64encode(b"admin:admin").decode()
    body = json.dumps(data).encode() if data is not None else None
    with request.urlopen(request.Request(url, body, headers), timeout=8) as response:
        return json.load(response)


def etcd():
    url = endpoint("etcd", 2379)
    version = call(url + "/version")["etcdserver"]
    assert version.startswith("3.5."), version
    key = base64.b64encode(f"/compatibility/{uuid.uuid4()}".encode()).decode()
    lease = call(url + "/v3/lease/grant", {"TTL": "3"})["ID"]
    value = base64.b64encode(b"instance-a").decode()
    call(url + "/v3/kv/put", {"key": key, "value": value, "lease": lease})
    assert call(url + "/v3/kv/range", {"key": key})["kvs"][0]["value"] == value
    start = time.monotonic()
    while call(url + "/v3/kv/range", {"key": key}).get("kvs"):
        if time.monotonic() - start > 12:
            raise RuntimeError("expired registration still visible")
        time.sleep(0.25)
    print(f"etcd={version} lease={lease} expired_after_s={time.monotonic()-start:.2f}")


def prometheus():
    url = endpoint("prometheus", 9090)
    version = call(url + "/api/v1/status/buildinfo")["data"]["version"]
    query = parse.urlencode({"query": 'up{job="prometheus"}'})
    result = call(url + "/api/v1/query?" + query)["data"]["result"]
    assert version.startswith("3.5.") and result and result[0]["value"][1] == "1"
    print(f"prometheus={version} self_scrape={result[0]['value']}")


def grafana():
    url = endpoint("grafana", 3000)
    version = call(url + "/api/health")["version"]
    assert version.startswith("12.3."), version
    uid = "compat-prometheus"
    sources = call(url + "/api/datasources", admin=True)
    if not any(source["uid"] == uid for source in sources):
        call(url + "/api/datasources", {
            "uid": uid, "name": uid, "type": "prometheus", "access": "proxy",
            "url": "http://prometheus:9090"
        }, admin=True)
    result = call(url + "/api/ds/query", {
        "from": "now-1m", "to": "now",
        "queries": [{"refId": "A", "datasource": {"uid": uid, "type": "prometheus"},
                     "expr": 'up{job="prometheus"}', "instant": True, "range": False}]
    }, admin=True)["results"]["A"]
    assert not result.get("error"), result
    values = result["frames"][0]["data"]["values"]
    assert values[-1][-1] == 1, values
    print(f"grafana={version} datasource={uid} prometheus_up={values[-1][-1]}")


def backlog():
    queue = "compat-observe-" + uuid.uuid4().hex
    prom = endpoint("prometheus", 9090)
    board = endpoint("grafana", 3000)
    metric = 'rabbitmq_queue_messages_ready{queue="' + queue + '"}'

    def broker(method, resource, body=None):
        args = ["docker", "compose", "exec", "-T", "grafana", "curl", "-fsS",
                "--max-time", "8", "-u", "guest:guest", "-X", method,
                "-H", "Content-Type: application/json"]
        if body is not None:
            args.extend(["-d", json.dumps(body)])
        data = subprocess.check_output(args + ["http://rabbitmq:15672/api/" + resource])
        return json.loads(data) if data else None

    def observe(expected, firing):
        deadline = time.monotonic() + 60
        while time.monotonic() < deadline:
            result = call(prom + "/api/v1/query?" + parse.urlencode({"query": metric}))
            series = result["data"]["result"]
            alerts = call(prom + "/api/v1/alerts")["data"]["alerts"]
            active = any(a["labels"].get("alertname") == "CompatibilityBacklog"
                         and a["labels"].get("queue") == queue and a["state"] == "firing"
                         for a in alerts)
            if series and float(series[0]["value"][1]) == expected and active == firing:
                response = call(board + "/api/ds/query", {
                    "from": "now-1m", "to": "now", "queries": [{
                        "refId": "A", "datasource": {"uid": "compat-prometheus", "type": "prometheus"},
                        "expr": metric, "instant": True, "range": False}]}, admin=True)
                frames = response["results"]["A"].get("frames", [])
                if frames and frames[0]["data"]["values"][-1][-1] == expected:
                    print(f"queue={queue} prometheus_ready={expected} grafana_ready={expected} alert_firing={active}")
                    return
            time.sleep(1)
        raise RuntimeError(f"backlog condition missing: expected={expected}, firing={firing}")

    resource = "queues/%2F/" + queue
    broker("PUT", resource, {"durable": False, "auto_delete": False, "arguments": {}})
    try:
        for _ in range(3):
            result = broker("POST", "exchanges/%2F/amq.default/publish",
                            {"properties": {}, "routing_key": queue, "payload": "probe", "payload_encoding": "string"})
            assert result["routed"]
        observe(3, True)
        messages = broker("POST", resource + "/get",
                          {"count": 3, "ackmode": "ack_requeue_false", "encoding": "auto", "truncate": 64})
        assert len(messages) == 3
        observe(0, False)
    finally:
        broker("DELETE", resource)


if __name__ == "__main__":
    probes = {"etcd": etcd, "prometheus": prometheus, "grafana": grafana, "backlog": backlog}
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("services", nargs="+", choices=probes)
    for service in parser.parse_args().services:
        probes[service]()
