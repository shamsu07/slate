"""Token-bucket rate limiter for Python HTTP clients."""

from __future__ import annotations

import threading
import time
from typing import Callable


class RateLimiter:
    """Limit token acquisition to a configured rate per second."""

    def __init__(
        self,
        rate: float,
        capacity: float | None = None,
        *,
        time_func: Callable[[], float] | None = None,
        sleep_func: Callable[[float], None] | None = None,
    ) -> None:
        if rate <= 0:
            raise ValueError("rate must be positive")

        resolved_capacity = max(1.0, rate) if capacity is None else capacity
        if resolved_capacity <= 0:
            raise ValueError("capacity must be positive")

        self._rate = float(rate)
        self._capacity = float(resolved_capacity)
        self._time_func = time.monotonic if time_func is None else time_func
        self._sleep_func = time.sleep if sleep_func is None else sleep_func
        self._lock = threading.Lock()
        self._tokens = self._capacity
        self._last_refill = self._time_func()

    def try_acquire(self, tokens: float = 1.0) -> bool:
        """Attempt to acquire tokens without blocking."""
        requested_tokens = self._validate_tokens(tokens)

        with self._lock:
            self._refill(self._time_func())
            if self._tokens < requested_tokens:
                return False

            self._tokens -= requested_tokens
            return True

    def acquire(self, tokens: float = 1.0) -> None:
        """Block until enough tokens are available."""
        requested_tokens = self._validate_tokens(tokens)

        while True:
            with self._lock:
                now = self._time_func()
                self._refill(now)
                if self._tokens >= requested_tokens:
                    self._tokens -= requested_tokens
                    return

                wait_time = (requested_tokens - self._tokens) / self._rate

            self._sleep_func(wait_time)

    def _refill(self, now: float) -> None:
        elapsed = now - self._last_refill
        if elapsed <= 0:
            return

        self._tokens = min(self._capacity, self._tokens + (elapsed * self._rate))
        self._last_refill = now

    def _validate_tokens(self, tokens: float) -> float:
        if tokens <= 0:
            raise ValueError("tokens must be positive")
        if tokens > self._capacity:
            raise ValueError("tokens cannot exceed bucket capacity")
        return float(tokens)
