"""Cross-process search leases used only to collect retired embedding indexes."""

import logging
import threading
import time
import uuid

from valkey.exceptions import ValkeyError

logger = logging.getLogger(__name__)


def _key(dataset, generation):
    return f"lig:index-readers:{dataset}:{generation}"


def has_readers(dataset, generation, redis):
    key = _key(dataset, generation)
    now = time.time()
    redis.zremrangebyscore(key, "-inf", now)
    return bool(redis.zcount(key, now, "+inf"))


class SearchReaders:
    def __init__(self, mapping, redis):
        self.keys = [_key(dataset, generation) for dataset, generation in mapping.items()]
        self.redis = redis
        self.identity = uuid.uuid4().hex
        self.stop = threading.Event()
        self.lost = threading.Event()
        self.thread = None

    def _refresh(self, *, initial=False):
        if not initial:
            renewed = self.redis.eval("""
                for _, key in ipairs(KEYS) do
                    local score = redis.call('ZSCORE', key, ARGV[1])
                    if not score or tonumber(score) <= tonumber(ARGV[2]) then
                        return 0
                    end
                end
                for _, key in ipairs(KEYS) do
                    redis.call('ZADD', key, ARGV[3], ARGV[1])
                    redis.call('EXPIRE', key, 360)
                end
                return 1
            """, len(self.keys), *self.keys, self.identity, time.time(), time.time() + 180)
            if renewed != 1:
                raise RuntimeError("Search reader lease expired")
            return
        with self.redis.pipeline(transaction=True) as pipe:
            for key in self.keys:
                pipe.zadd(key, {self.identity: time.time() + 180})
                pipe.expire(key, 360)
            pipe.execute()

    def start(self):
        if not self.keys:
            return
        self._refresh(initial=True)
        self.thread = threading.Thread(target=self._heartbeat, daemon=True)
        self.thread.start()

    def _heartbeat(self):
        while not self.stop.wait(30):
            try:
                self._refresh()
            except (ValkeyError, OSError, RuntimeError):
                self.lost.set()
                return

    def check(self):
        if self.lost.is_set():
            raise RuntimeError("Search index lease was lost; retry the search.")

    def close(self):
        self.stop.set()
        if self.thread:
            self.thread.join(timeout=5)
        try:
            for key in self.keys:
                self.redis.zrem(key, self.identity)
        except (ValkeyError, OSError):
            # Crash/failure leases expire without retaining retired indexes forever.
            logger.warning("Search reader cleanup unavailable; its lease will expire")
