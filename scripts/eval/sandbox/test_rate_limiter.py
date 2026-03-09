import unittest

from rate_limiter import RateLimiter


class FakeClock:
    def __init__(self) -> None:
        self.current = 0.0
        self.sleep_calls: list[float] = []

    def now(self) -> float:
        return self.current

    def sleep(self, seconds: float) -> None:
        self.sleep_calls.append(seconds)
        self.current += seconds

    def advance(self, seconds: float) -> None:
        self.current += seconds


class RateLimiterTests(unittest.TestCase):
    def test_initial_burst_uses_full_capacity(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(3, time_func=clock.now, sleep_func=clock.sleep)

        self.assertTrue(limiter.try_acquire())
        self.assertTrue(limiter.try_acquire())
        self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())
        self.assertEqual(clock.sleep_calls, [])

    def test_tokens_refill_over_time(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, time_func=clock.now, sleep_func=clock.sleep)

        self.assertTrue(limiter.try_acquire())
        self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())

        clock.advance(0.5)
        self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())

        clock.advance(0.5)
        self.assertTrue(limiter.try_acquire())

    def test_default_capacity_supports_rates_below_one_token_per_second(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(0.5, time_func=clock.now, sleep_func=clock.sleep)

        self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())

        clock.advance(2.0)
        self.assertTrue(limiter.try_acquire())

    def test_custom_capacity_controls_burst_size(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, capacity=4, time_func=clock.now, sleep_func=clock.sleep)

        for _ in range(4):
            self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())

        clock.advance(0.5)
        self.assertTrue(limiter.try_acquire())
        self.assertFalse(limiter.try_acquire())

    def test_acquire_waits_until_token_is_available(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, time_func=clock.now, sleep_func=clock.sleep)

        limiter.acquire()
        limiter.acquire()
        limiter.acquire()

        self.assertEqual(clock.sleep_calls, [0.5])
        self.assertAlmostEqual(clock.current, 0.5)

    def test_acquire_waits_for_full_custom_burst_request(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, capacity=4, time_func=clock.now, sleep_func=clock.sleep)

        for _ in range(4):
            limiter.acquire()

        limiter.acquire(4)

        self.assertEqual(clock.sleep_calls, [2.0])
        self.assertAlmostEqual(clock.current, 2.0)
        self.assertFalse(limiter.try_acquire())

    def test_acquire_waits_only_for_missing_tokens_in_partial_custom_burst_request(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, capacity=4, time_func=clock.now, sleep_func=clock.sleep)

        for _ in range(4):
            limiter.acquire()

        clock.advance(1.5)
        limiter.acquire(4)

        self.assertEqual(clock.sleep_calls, [0.5])
        self.assertAlmostEqual(clock.current, 2.0)
        self.assertFalse(limiter.try_acquire())

    def test_invalid_requests_raise_errors(self) -> None:
        clock = FakeClock()
        limiter = RateLimiter(2, time_func=clock.now, sleep_func=clock.sleep)

        with self.assertRaises(ValueError):
            limiter.try_acquire(0)

        with self.assertRaises(ValueError):
            limiter.acquire(3)

    def test_invalid_constructor_values_raise_errors(self) -> None:
        with self.assertRaises(ValueError):
            RateLimiter(0)

        with self.assertRaises(ValueError):
            RateLimiter(2, capacity=0)


if __name__ == "__main__":
    unittest.main()
