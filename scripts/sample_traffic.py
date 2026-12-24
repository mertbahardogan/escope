import json
import random
import time
from dataclasses import dataclass
from http.client import HTTPConnection

PORT = 9200
TIMEOUT_SECONDS = 30
MIN_FREE_BYTES = 5 * 1024**3
BATCH_SIZE = 500
PHASE_SECONDS = 30
RUN_SECONDS = 4 * 60 * 60
QUIET_SEARCHES = 4
BUSY_SEARCHES = 16
SEARCHES_PER_BATCH = 4
WRITES_PER_BATCH = 5
EXAMPLE_DOCUMENT = 1
SAMPLE_VERSION = "escope-sample-v1"
BULK_PATH = "/_bulk?filter_path=errors,items.*.error"
HISTORY_SECONDS = 24 * 60 * 60
MILLIS_PER_SECOND = 1000

BRANDS = ("Café Norte", "Fjord", "Alpine", "Élan", "Koru", "Vista")
COLORS = ("graphite", "mint", "navy", "ivory", "sand", "olive")
PRODUCTS = (
    ("audio", "Wireless Headphones", "Foldable headphones with noise cancellation and a padded band"),
    ("computing", "Travel Laptop", "A lightweight laptop with a backlit keyboard and long battery life"),
    ("outdoors", "Hiking Backpack", "Waterproof hiking pack with adjustable straps and a rain cover"),
    ("running", "Trail Sneakers", "Breathable running shoes with cushioned soles for rocky trails"),
    ("kitchen", "Coffee Grinder", "Adjustable steel burrs for espresso and filter coffee"),
    ("lighting", "Reading Lamp", "A rechargeable reading light with three brightness settings"),
)
REVIEWS = (
    "The finish wore off in a week. I returned it.",
    "The packaging was damaged and delivery took too long.",
    "Works as described. The instructions could be clearer.",
    "Comfortable to use every day and easy to clean.",
    "Excellent build quality. I would buy this again.",
)
SERVICES = ("checkout", "inventory", "search", "payments", "shipping", "catalog")
REGIONS = ("eu-west", "us-east", "ap-south", "eu-central")
OUTCOMES = (
    (200, "info", "request completed", 25),
    (201, "info", "record created", 50),
    (404, "warn", "resource missing", 70),
    (503, "error", "upstream connection failure", 410),
    (504, "error", "gateway timeout", 1250),
)
OUTCOME_WEIGHTS = (70, 18, 7, 3, 2)

KEYWORD = {"type": "keyword"}
FOLDED = {"type": "keyword", "normalizer": "folded_keyword"}
INTEGER = {"type": "integer"}
TEXT = {"type": "text", "term_vector": "with_positions_offsets"}
SEARCHABLE = {**TEXT, "analyzer": "folded_text", "search_analyzer": "expanded_search"}
SKU_TOKENIZER = "sku_parts"
SKU_ANALYZER = "sku_folded"
VECTOR_DIMENSIONS = 128
IMAGE_DIMENSIONS = 256
ANALYSIS = {
    "tokenizer": {SKU_TOKENIZER: {"type": "pattern", "pattern": r"[\s_./-]+"}},
    "normalizer": {"folded_keyword": {"type": "custom", "filter": ["lowercase", "asciifolding"]}},
    "filter": {
        "prefixes": {"type": "edge_ngram", "min_gram": 2, "max_gram": 15, "preserve_original": True},
        "alternatives": {"type": "synonym_graph", "synonyms": [
            "headphones, headset", "laptop, notebook", "sneakers, trainers",
            "failure, error", "timeout, deadline",
        ]},
    },
    "analyzer": {
        name: {"type": "custom", "tokenizer": "standard", "filter": ["lowercase", "asciifolding", *extra]}
        for name, extra in (("folded_text", []), ("autocomplete", ["prefixes"]), ("expanded_search", ["alternatives"]))
    },
}

ANALYSIS["analyzer"][SKU_ANALYZER] = {
    "type": "custom", "tokenizer": SKU_TOKENIZER, "filter": ["lowercase", "asciifolding"],
}


@dataclass(frozen=True)
class Dataset:
    alias: str
    count: int
    shards: int
    fields: dict
    replicas: int = 1

    @property
    def index(self):
        return self.alias + "-v1"

    def schema(self):
        return {
            "aliases": {self.alias: {}},
            "settings": {"number_of_shards": self.shards, "number_of_replicas": self.replicas, "analysis": ANALYSIS},
            "mappings": {
                "_meta": {"source": SAMPLE_VERSION}, "dynamic": "strict",
                "properties": {"@timestamp": {"type": "date"}, **self.fields},
            },
        }


EXAMPLE = Dataset("example", 1000, 1, {
    "sku": {**TEXT, "analyzer": SKU_ANALYZER, "search_analyzer": "expanded_search"},
    "embedding": {"type": "dense_vector", "dims": VECTOR_DIMENSIONS, "index": True,
                  "index_options": {"type": "int8_hnsw", "m": 16, "ef_construction": 100}},
})
IMAGES = Dataset("images", 500, 1, {
    "sku": KEYWORD,
    "embedding": {"type": "dense_vector", "dims": IMAGE_DIMENSIONS, "index": True,
                  "index_options": {"type": "hnsw", "m": 24, "ef_construction": 100}},
}, replicas=0)
CATALOG = Dataset("products", 12000, 3, {
    "title": {**SEARCHABLE, "fields": {
        "raw": FOLDED,
        "prefix": {"type": "text", "analyzer": "autocomplete", "search_analyzer": "folded_text"},
    }},
    "description": {**TEXT, "analyzer": "english"},
    "brand": FOLDED, "category": KEYWORD, "price": {"type": "scaled_float", "scaling_factor": 100},
    "available": {"type": "boolean"},
    "variants": {"type": "nested", "properties": {"color": FOLDED, "stock": INTEGER}},
})
FEEDBACK = Dataset("reviews", 6000, 1, {
    "product_id": KEYWORD, "rating": INTEGER, "review": {**TEXT, "analyzer": "english"},
})
REQUEST_FIELDS = {"service": FOLDED, "region": KEYWORD, "status": INTEGER, "duration_ms": INTEGER}
EVENTS = Dataset("events", 24000, 3, {
    **REQUEST_FIELDS, "level": KEYWORD, "message": {**SEARCHABLE, "fields": {"raw": KEYWORD}},
})
ACCESS = Dataset("requests", 8000, 2, {
    **REQUEST_FIELDS, "method": KEYWORD, "path": KEYWORD, "client_id": KEYWORD,
})


def document(dataset, number, timestamp):
    row = {"@timestamp": timestamp}
    if dataset is EXAMPLE or dataset is IMAGES:
        generator = random.Random(number)
        row.update(sku=f"Café-Laptop_AB/{number:04d}",
                   embedding=[generator.uniform(-1, 1) for _ in range(dataset.fields["embedding"]["dims"])])
    elif dataset is CATALOG:
        category, name, description = PRODUCTS[(number - 1) % len(PRODUCTS)]
        brand = BRANDS[((number - 1) // len(PRODUCTS)) % len(BRANDS)]
        variants = [{"color": color, "stock": random.randint(0, 30)} for color in random.sample(COLORS, 2)]
        row.update(title=f"{brand} {name} {number:05d}", brand=brand, category=category,
                   description=description, variants=variants, available=any(v["stock"] for v in variants),
                   price=random.randint(1200, 99000) / 100)
    elif dataset is FEEDBACK:
        rating = random.randint(1, len(REVIEWS))
        row.update(product_id=str(random.randint(1, CATALOG.count)), rating=rating, review=REVIEWS[rating - 1])
    else:
        service = random.choice(SERVICES)
        status, level, message, duration = random.choices(OUTCOMES, weights=OUTCOME_WEIGHTS)[0]
        row.update(service=service, status=status, region=random.choice(REGIONS),
                   duration_ms=random.randint(duration, duration * 3))
        if dataset is EVENTS:
            row.update(level=level, message=f"{service} {message} in {row['region']}")
        else:
            row.update(method="POST" if status == 201 else "GET", path=f"/api/v1/{service}",
                       client_id=f"client-{random.randint(1, 1000)}")
    return row


class Cluster:
    def __init__(self, name, primary, secondary):
        self.name = "escope-" + name
        self.http = HTTPConnection(name + "-a", PORT, timeout=TIMEOUT_SECONDS)
        self.primary = primary
        self.secondary = secondary

    def call(self, method, path, body=None, missing_ok=False):
        if isinstance(body, bytes):
            content_type = "application/x-ndjson"
        else:
            content_type = "application/json"
            if body is not None:
                body = json.dumps(body).encode()
        self.http.request(method, path, body, {"Content-Type": content_type})
        response = self.http.getresponse()
        data = json.load(response)
        if missing_ok and response.status == 404:
            return None
        if response.status >= 300 or data.get("errors") or data.get("_shards", {}).get("failed"):
            raise RuntimeError(f"{self.name} {path} failed: {str(data)[:800]}")
        return data

    def check(self):
        if self.call("GET", "/")["cluster_name"] != self.name:
            raise RuntimeError(f"Expected the local {self.name} cluster")
        nodes = self.call("GET", "/_nodes/stats/fs?filter_path=nodes.*.fs.total.available_in_bytes")["nodes"]
        if min(n["fs"]["total"]["available_in_bytes"] for n in nodes.values()) < MIN_FREE_BYTES:
            raise RuntimeError("Stopping sample traffic because less than 5 GiB is free")

    def write(self, dataset, numbers, initial=False):
        now = int(time.time() * MILLIS_PER_SECOND)
        lines = []
        for number in numbers:
            timestamp = now - random.randrange(HISTORY_SECONDS) * MILLIS_PER_SECOND if initial else now
            lines.append(json.dumps({"index": {"_id": str(number)}}))
            lines.append(json.dumps(document(dataset, number, timestamp)))
        self.call("POST", "/" + dataset.index + BULK_PATH, ("\n".join(lines) + "\n").encode())

    def seed(self):
        for dataset in (self.primary, self.secondary, EXAMPLE, IMAGES):
            path = "/" + dataset.index
            existing = self.call("GET", path + "/_mapping", missing_ok=True)
            if existing is None:
                self.call("PUT", path + "?wait_for_active_shards=all", dataset.schema())
            elif existing.get(dataset.index, {}).get("mappings", {}).get("_meta", {}).get("source") != SAMPLE_VERSION:
                raise RuntimeError(f"Refusing to write to existing non-sample index {dataset.index}")
            count = self.call("GET", path + "/_count")["count"]
            if count < dataset.count:
                for start in range(1, dataset.count + 1, BATCH_SIZE):
                    self.write(dataset, range(start, min(start + BATCH_SIZE, dataset.count + 1)), initial=True)
                self.call("POST", path + "/_refresh")
                count = self.call("GET", path + "/_count")["count"]
            print(f"{self.name} {dataset.index} ready with {count} documents")


def catalog_query():
    return random.choice([
        (CATALOG, {"query": {"multi_match": {
            "query": random.choice(["headset", "notebook", "trainers", "coffee", "reading", "hiking"]),
            "fields": ["title^3", "description"],
        }}}),
        (CATALOG, {"query": {"match": {"title.prefix": random.choice(["wire", "lap", "trav", "snea"])}}}),
        (CATALOG, {"query": {"nested": {"path": "variants", "query": {
            "term": {"variants.color": random.choice(COLORS)},
        }}}, "sort": [{"price": "asc"}]}),
        (CATALOG, {"size": 0, "query": {"range": {"price": {"lte": random.randint(100, 950)}}},
                   "aggs": {"categories": {"terms": {"field": "category"}, "aggs": {
                       "brands": {"terms": {"field": "brand"}}, "prices": {"stats": {"field": "price"}},
                   }}}}),
        (FEEDBACK, {"query": {"range": {"rating": {"gte": random.randint(2, 5)}}}, "sort": [{"@timestamp": "desc"}]}),
    ])


def event_query():
    return random.choice([
        (EVENTS, {"query": {"bool": {
            "must": {"match": {"message": random.choice(["deadline", "error", "resource", "completed"])}},
            "filter": [
                {"range": {"@timestamp": {"gte": f"now-{random.randint(1, 24)}h"}}},
                random.choice([{"term": {"region": random.choice(REGIONS)}},
                               {"term": {"service": random.choice(SERVICES)}}]),
            ],
        }}, "aggs": {"codes": {"terms": {"field": "status"}}}}),
        (EVENTS, {"query": {"term": {"service": random.choice(SERVICES)}}, "sort": [{"@timestamp": "desc"}]}),
        (EVENTS, {"size": 0, "query": {"range": {"@timestamp": {"gte": f"now-{random.randint(1, 24)}h"}}},
                  "aggs": {"timeline": {"date_histogram": {"field": "@timestamp", "fixed_interval": "30m"},
                                        "aggs": {"levels": {"terms": {"field": "level"}}}}}}),
        (EVENTS, {"size": 0, "aggs": {"services": {"terms": {"field": "service"},
                                                 "aggs": {"latency": {"percentiles": {"field": "duration_ms"}}}}}}),
        (ACCESS, {"size": 0, "query": {"term": {"region": random.choice(REGIONS)}},
                  "aggs": {"clients": {"cardinality": {"field": "client_id"}}, "codes": {"terms": {"field": "status"}}}}),
    ])


def main():
    catalog = Cluster("catalog", CATALOG, FEEDBACK)
    events = Cluster("events", EVENTS, ACCESS)
    for cluster in (catalog, events):
        cluster.check()
        cluster.seed()
    started = time.monotonic()
    phase = -1
    while time.monotonic() - started < RUN_SECONDS:
        tick = time.monotonic()
        current = int(tick - started) // PHASE_SECONDS
        if current != phase:
            phase = current
            catalog.check()
            events.check()
            busy = catalog if phase % 2 == 0 else events
            print(f"Busier cluster for the next {PHASE_SECONDS}s: {busy.name}")
        for slot in range(BUSY_SEARCHES):
            for cluster, query in ((catalog, catalog_query), (events, event_query)):
                stride = 1 if cluster is busy else BUSY_SEARCHES // QUIET_SEARCHES
                if slot % stride:
                    continue
                if slot % (stride * SEARCHES_PER_BATCH) == 0:
                    for dataset, count in ((cluster.primary, WRITES_PER_BATCH), (cluster.secondary, 1)):
                        ids = range(EXAMPLE_DOCUMENT + 1, dataset.count + 1)
                        cluster.write(dataset, random.sample(ids, count))
                if slot == 0:
                    dataset = random.choice((EXAMPLE, IMAGES))
                    body = {"knn": {"field": "embedding", "query_vector": document(dataset, EXAMPLE_DOCUMENT, 0)["embedding"],
                                    "k": 5, "num_candidates": 50}, "_source": ["sku"]}
                else:
                    dataset, body = query()
                cluster.call("POST", f"/{dataset.index}/_search", body)
            time.sleep(max(0, tick + (slot + 1) / BUSY_SEARCHES - time.monotonic()))
    print("Traffic complete. Restart the traffic service for another run.")


if __name__ == "__main__":
    main()
