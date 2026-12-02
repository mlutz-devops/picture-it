"""Public device configuration. Paths are relative to the board filesystem root."""

# Public endpoint. Never put credentials in this URL.
WS_URL = "wss://picture-it.michaellutz.org/ws"
TLS_CA_FILE = "certs/root.der"

# Physical resolution confirmed as 64x32; verify orientation/color order on board.
DISPLAY_WIDTH = 64
DISPLAY_HEIGHT = 32
DISPLAY_ROTATION = 0  # 0 or 180; 90/270 require a different logical grid.
DISPLAY_BRIGHTNESS = 0.20  # Software RGB scaling, not a power/current limiter.
PANEL_TYPE = "PANEL_GENERIC"
COLOR_ORDER = "COLOR_ORDER_RGB"
STB_INVERT = False

CONNECT_TIMEOUT_SECONDS = 15
WIFI_TIMEOUT_SECONDS = 20
READ_TIMEOUT_MS = 1000
HEARTBEAT_INTERVAL_MS = 20000
HEARTBEAT_TIMEOUT_MS = 15000
STABLE_CONNECTION_MS = 60000
RETRY_MIN_SECONDS = 1
RETRY_MAX_SECONDS = 60
AUTH_RETRY_SECONDS = 60
MAX_MESSAGE_BYTES = 32768  # 64x32 RGB JSON needs ~29 KiB at worst (compact).
MAX_HTTP_HEADER_BYTES = 8192
NTP_HOST = "pool.ntp.org"
NTP_TIMEOUT_SECONDS = 5
MIN_CLOCK_YEAR = 2025
