"""Hardware-only Wi-Fi and clock bootstrap. Never prints credentials."""

import time


def connect(config, secrets):
    import network

    wlan = network.WLAN(network.STA_IF)
    wlan.active(True)
    if wlan.isconnected():
        return wlan
    wlan.disconnect()
    wlan.connect(secrets.WIFI_SSID, secrets.WIFI_PASSWORD)
    started = time.ticks_ms()
    while not wlan.isconnected():
        if wlan.status() < 0:
            raise OSError("Wi-Fi connection failed")
        if time.ticks_diff(time.ticks_ms(), started) >= config.WIFI_TIMEOUT_SECONDS * 1000:
            wlan.disconnect()
            raise OSError("Wi-Fi connection timed out")
        time.sleep_ms(200)
    return wlan


def sync_clock(config):
    import ntptime

    ntptime.host = config.NTP_HOST
    ntptime.timeout = config.NTP_TIMEOUT_SECONDS
    # NTP failure may use an already plausible RTC, but never disables TLS checks.
    try:
        ntptime.settime()
    except OSError:
        if time.gmtime()[0] < config.MIN_CLOCK_YEAR:
            raise OSError("Clock unavailable; retrying before TLS")
        print("NTP unavailable; using existing RTC for certificate validation")
    if time.gmtime()[0] < config.MIN_CLOCK_YEAR:
        raise OSError("Clock is not plausible for certificate validation")
