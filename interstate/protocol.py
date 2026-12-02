"""Hardware-independent configuration and RGB message validation."""

import json


def validate_config(config, secrets):
    from transport import parse_url, validate_headers

    parse_url(config.WS_URL)
    validate_headers(secrets.AUTH_HEADERS)
    if not secrets.WIFI_SSID or not secrets.WIFI_PASSWORD:
        raise ValueError("Set Wi-Fi credentials in secrets.py")
    if "YOUR_" in secrets.WIFI_SSID or "YOUR_" in secrets.WIFI_PASSWORD:
        raise ValueError("Replace placeholder Wi-Fi credentials")
    if any("YOUR_" in value for value in secrets.AUTH_HEADERS.values()):
        raise ValueError("Replace placeholder authentication headers")
    if type(config.DISPLAY_WIDTH) is not int or type(config.DISPLAY_HEIGHT) is not int:
        raise ValueError("Display dimensions must be integers")
    if config.DISPLAY_WIDTH <= 0 or config.DISPLAY_HEIGHT <= 0:
        raise ValueError("Display dimensions must be positive")
    if config.DISPLAY_ROTATION not in (0, 180):
        raise ValueError("Display rotation must be 0 or 180")
    if not 0 < config.DISPLAY_BRIGHTNESS <= 1:
        raise ValueError("Display brightness must be greater than 0 and at most 1")
    for name in (
        "CONNECT_TIMEOUT_SECONDS", "WIFI_TIMEOUT_SECONDS", "READ_TIMEOUT_MS",
        "HEARTBEAT_INTERVAL_MS", "HEARTBEAT_TIMEOUT_MS", "STABLE_CONNECTION_MS",
        "RETRY_MIN_SECONDS", "RETRY_MAX_SECONDS", "AUTH_RETRY_SECONDS",
        "MAX_MESSAGE_BYTES", "MAX_HTTP_HEADER_BYTES", "NTP_TIMEOUT_SECONDS",
    ):
        if getattr(config, name) <= 0:
            raise ValueError("Timeouts and resource limits must be positive")
    if config.RETRY_MAX_SECONDS < config.RETRY_MIN_SECONDS:
        raise ValueError("Retry maximum must be at least retry minimum")
    if not config.TLS_CA_FILE:
        raise ValueError("Configure a trusted root CA certificate")


def decode_grid(payload, width, height):
    """Return a fully validated grid, or None for non-grid/empty-state messages."""
    message = json.loads(payload)
    if not isinstance(message, dict):
        raise ValueError("Message must be an object")
    if message.get("type") != "color" or message.get("grid") is None:
        return None
    grid = message["grid"]
    if not isinstance(grid, list) or len(grid) != height:
        raise ValueError("Wrong grid height")
    for row in grid:
        if not isinstance(row, list) or len(row) != width:
            raise ValueError("Wrong grid width")
        for pixel in row:
            if not isinstance(pixel, list) or len(pixel) != 3:
                raise ValueError("Pixels must be RGB triplets")
            for channel in pixel:
                if type(channel) is not int or not 0 <= channel <= 255:
                    raise ValueError("RGB channels must be integers in 0..255")
    return grid
